#!/usr/bin/env node

import fs from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import {
  linkedRoutesByOffset,
  runtimeJourneys,
} from "./lib/runtime_npc_manifest.js";
import { auditNPCTransitions } from "./lib/npc_transition_audit.js";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const sourcePath = path.join(root, "data/source/scheduled-actors.json");
const transitionPath = path.join(
  root,
  "data/source/native-map-transitions.json",
);
const motionPath = path.join(
  root,
  "data/source/scheduled-actor-motions.json",
);
const outputPath = path.join(
  root,
  "internal/npcdata/manifest.json",
);
const auditPath = path.join(
  root,
  "internal/npcdata/transition-audit.json",
);

const harborAreas = new Set(["MFSY", "MKSG", "MS08"]);

function runtimePlaybackWorldIds(actor, areaWorlds, actorVariantCounts) {
  if (!Array.isArray(actor.playbackAreas) || !Array.isArray(actor.sourceContexts)) {
    throw new Error(`Missing playback scope for ${actor.instanceId}`);
  }
  const selected = actor.scheduleVariants.find(
    (variant) => variant.scheduleVariantId === actor.defaultScheduleVariantId,
  );
  const authoredAreas = new Set([
    ...actor.playbackAreas,
    ...selected.journeys.flatMap((journey) => journey.areas || []),
  ]);
  if (actorVariantCounts.get(actor.actorCode) > 1) {
    for (const area of [...authoredAreas]) {
      if (
        (actor.sourceContexts.includes("MFSY") && !harborAreas.has(area))
        || (actor.sourceContexts.includes("D000") && harborAreas.has(area))
      ) {
        authoredAreas.delete(area);
      }
    }
  }
  return [...new Set([...authoredAreas]
    .map((area) => areaWorlds[area])
    .filter(Boolean))];
}

function runtimeActor(
  actor,
  linkedRoutes,
  movementProfiles,
  areaWorlds,
  actorVariantCounts,
) {
  if (!actor.scheduleVariants.some(
    (variant) => variant.scheduleVariantId === actor.defaultScheduleVariantId,
  )) {
    throw new Error(`Missing default schedule variant for ${actor.instanceId}`);
  }
  const scheduleVariants = actor.scheduleVariants.map((variant) => {
    const journeys = runtimeJourneys(actor, variant, linkedRoutes);
    for (const journey of journeys) {
      for (const operation of journey.operations) {
        if (operation.operation !== 1) continue;
        const key = `0x${Number.parseInt(operation.movementMode, 16).toString(16)}`;
        const step = movementProfiles[key]?.nativePathStepPerUpdate;
        if (!(step > 0)) {
          throw new Error(
            `Missing native motion path step for ${operation.movementMode}`,
          );
        }
        operation.nativePathStepPerUpdate = step;
      }
    }
    return {
      scheduleVariantId: variant.scheduleVariantId,
      selectorIndices: variant.selectorIndices,
      journeys,
    };
  });
  return {
    instanceId: actor.instanceId,
    actorCode: actor.actorCode,
    label: actor.label,
    modelCode: actor.modelCode,
    modelOverrides: actor.modelOverrides || [],
    nativeDefaultPathSpeedPerGameSecond:
      actor.nativeDefaultPathSpeedPerGameSecond,
    nativeDefaultMotionStateId: actor.nativeDefaultMotionStateId,
    defaultArea: actor.defaultArea,
    playbackWorldIds: runtimePlaybackWorldIds(
      actor,
      areaWorlds,
      actorVariantCounts,
    ),
    scheduleSelector: actor.scheduleSelector,
    defaultScheduleVariantId: actor.defaultScheduleVariantId,
    scheduleVariants,
  };
}

function schedulerAreaWorlds(manifestAreaWorlds, nativeTransitions) {
  if (nativeTransitions.schema !== "new-yokosuka-native-map-transitions-v2") {
    throw new Error("The native map transition schema is unsupported");
  }
  const transitionGroups = [
    {
      transitions: nativeTransitions.d000DirectTransitions,
      runtimeVolumes: false,
    },
    {
      transitions: nativeTransitions.reverseMatchedD000Transitions,
      runtimeVolumes: false,
    },
    {
      transitions: nativeTransitions.runtimeNativeVolumeTransitions,
      runtimeVolumes: true,
    },
  ];
  if (transitionGroups.some(({ transitions }) => !Array.isArray(transitions))) {
    throw new Error("The Dobuita transition catalogs are missing");
  }

  const candidateAreas = new Set();
  const supportedInteriors = new Map();
  for (const { transitions, runtimeVolumes } of transitionGroups) {
    for (const transition of transitions) {
      if (transition?.source?.area !== "D000") continue;
      const area = transition.destination?.area;
      const worldId = transition.destination?.worldId;
      if (runtimeVolumes && !/^D[A-Z0-9]{3}$/.test(area)) continue;
      if (!/^[A-Z0-9]{4}$/.test(area) || area === "D000") {
        throw new Error(`Invalid Dobuita destination area in ${transition.id}`);
      }
      candidateAreas.add(area);
      if (transition.supported !== true) continue;
      if (typeof worldId !== "string" || worldId.length === 0) {
        throw new Error(`Missing destination world in ${transition.id}`);
      }
      const existing = supportedInteriors.get(area);
      if (existing && existing !== worldId) {
        throw new Error(
          `Conflicting supported worlds for ${area}: ${existing} and ${worldId}`,
        );
      }
      supportedInteriors.set(area, worldId);
    }
  }
  if (supportedInteriors.size === 0) {
    throw new Error("No supported Dobuita interiors were found");
  }

  const areaWorlds = { ...manifestAreaWorlds };
  for (const area of candidateAreas) {
    const sourceWorld = areaWorlds[area];
    const derivedWorld = supportedInteriors.get(area);
    if (sourceWorld && sourceWorld !== derivedWorld) {
      throw new Error(
        derivedWorld
          ? `Scheduled actor world for ${area} conflicts with transition data`
          : `Scheduled actor world for unsupported interior ${area} is not allowed`,
      );
    }
    delete areaWorlds[area];
  }
  for (const [area, worldId] of [...supportedInteriors].sort()) {
    areaWorlds[area] = worldId;
  }
  return areaWorlds;
}

const [manifest, nativeTransitions] = await Promise.all([
  fs.readFile(sourcePath, "utf8").then(JSON.parse),
  fs.readFile(transitionPath, "utf8").then(JSON.parse),
]);
const motionManifest = JSON.parse(await fs.readFile(motionPath, "utf8"));
const linkedRoutes = linkedRoutesByOffset(manifest);
const areaWorlds = schedulerAreaWorlds(manifest.areaWorlds, nativeTransitions);
const actorVariantCounts = new Map();
for (const actor of manifest.actors) {
  actorVariantCounts.set(
    actor.actorCode,
    (actorVariantCounts.get(actor.actorCode) || 0) + 1,
  );
}
const actors = manifest.actors.map(
  (actor) => runtimeActor(
    actor,
    linkedRoutes,
    motionManifest.movementProfiles,
    areaWorlds,
    actorVariantCounts,
  ),
);
const output = {
  schema: "new-yokosuka-server-npcs-v1",
  generatedFrom: [
    "data/source/scheduled-actors.json",
    "data/source/native-map-transitions.json",
  ],
  areaWorlds,
  actors,
};

await fs.mkdir(path.dirname(outputPath), { recursive: true });
await fs.writeFile(outputPath, `${JSON.stringify(output)}\n`);
const transitions = auditNPCTransitions(actors.flatMap((actor) => (
  actor.scheduleVariants.map((variant) => ({
    ...actor,
    scheduleVariantId: variant.scheduleVariantId,
    journeys: variant.journeys,
  }))
)));
const classifications = {};
for (const transition of transitions) {
  classifications[transition.classification] = (
    classifications[transition.classification] || 0
  ) + 1;
}
await fs.writeFile(auditPath, `${JSON.stringify({
  schema: "new-yokosuka-npc-transition-audit-v1",
  generatedFrom: "internal/npcdata/manifest.json",
  summary: {
    transitionCount: transitions.length,
    visibleWarpCount: transitions.filter(
      (transition) => transition.visibleWarp,
    ).length,
    classifications,
  },
  transitions,
})}\n`);
process.stdout.write(
  `Wrote ${actors.length} server NPC definitions to `
  + `${path.relative(root, outputPath)} and audited `
  + `${transitions.length} route transitions.\n`,
);
