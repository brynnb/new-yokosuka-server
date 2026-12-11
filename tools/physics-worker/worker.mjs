#!/usr/bin/env node
// Authoritative Lightyear + deterministic Rapier 3D physics worker sidecar
// managed by the Go server over NDJSON stdin/stdout.

import fs from "node:fs";
import path from "node:path";
import readline from "node:readline";
import { fileURLToPath } from "node:url";
import {
  DEFAULT_INPUT_REDUNDANCY,
  InputBuffer,
  applyInputMessage,
  encodeInputMessage,
} from "./shared/netcode/lightyear/InputBuffer.js";
import {
  decodeBinaryTerrainTrimesh,
} from "./shared/physics/BinaryTerrainTrimesh.js";
import {
  buildNativeCollisionWallTrimesh,
} from "./shared/physics/NativeWorldCollisionGeometry.js";
import {
  PHYSICS_FIXED_DT,
  RapierForkliftWorld,
  initRapier,
} from "./shared/physics/RapierForkliftWorld.js";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const COLLISIONS_DIR = path.join(__dirname, "shared/collisions");
const TERRAIN_DIR = path.join(__dirname, "shared/terrain");
const FIXED_DT_MS = PHYSICS_FIXED_DT * 1000;
const BROADCAST_STRIDE_TICKS = 3; // 20 Hz state snapshots from 60 Hz sim
const MAX_CATCHUP_TICKS_PER_WAKE = 4;

const ZERO_INPUT = Object.freeze({ t: 0, s: 0, l: 0 });

const WORLD_COLLISION_AREA = {
  ma00: "MFSY",
  mfsy: "MFSY",
  ma00race: "MA00",
};

const trimeshCache = new Map();
const terrainCache = new Map();

function loadWallTrimeshForWorld(worldId) {
  const area = WORLD_COLLISION_AREA[worldId];
  if (!area) return null;
  if (trimeshCache.has(area)) return trimeshCache.get(area);
  const filePath = path.join(COLLISIONS_DIR, `${area}.json`);
  let trimesh = null;
  try {
    const json = JSON.parse(fs.readFileSync(filePath, "utf8"));
    trimesh = buildNativeCollisionWallTrimesh(json);
  } catch (err) {
    process.stderr.write(`[physics-worker] collision load failed for ${area}: ${err.message}\n`);
  }
  trimeshCache.set(area, trimesh);
  return trimesh;
}

function loadTerrainTrimeshForWorld(worldId) {
  const area = WORLD_COLLISION_AREA[worldId];
  if (!area) return null;
  if (terrainCache.has(area)) return terrainCache.get(area);
  const filePath = path.join(TERRAIN_DIR, `${area}.bin`);
  let trimesh = null;
  try {
    const buf = fs.readFileSync(filePath);
    trimesh = decodeBinaryTerrainTrimesh(buf);
  } catch (err) {
    process.stderr.write(`[physics-worker] terrain load failed for ${area}: ${err.message}\n`);
  }
  terrainCache.set(area, trimesh);
  return trimesh;
}

function clamp(v, min, max) {
  const n = Number(v);
  if (!Number.isFinite(n)) return 0;
  return Math.max(min, Math.min(max, n));
}

function sanitizeCompactInput(raw) {
  if (!raw || typeof raw !== "object") return { t: 0, s: 0, l: 0 };
  const t = clamp(raw.t ?? raw.throttle ?? 0, -1, 1);
  const s = clamp(raw.s ?? raw.steering ?? 0, -1, 1);
  const l = clamp(raw.l ?? raw.lift ?? 0, -1, 1);
  return { t, s, l };
}

function compactToStepInput(compact) {
  if (!compact) return { throttle: 0, steering: 0, lift: 0 };
  return {
    throttle: compact.t || 0,
    steering: compact.s || 0,
    lift: compact.l || 0,
  };
}

function roundNum(v) {
  return Number.isFinite(v) ? v : 0;
}

function sendEvent(obj) {
  process.stdout.write(`${JSON.stringify(obj)}\n`);
}

class WorldRoom {
  constructor(worldId) {
    this.worldId = worldId;
    this.active = false;
    this.terrainTrimesh = loadTerrainTrimeshForWorld(worldId);
    this.wallTrimesh = loadWallTrimeshForWorld(worldId);
    this.sim = new RapierForkliftWorld({
      groundY: 0,
      terrainTrimesh: this.terrainTrimesh,
      wallTrimesh: this.wallTrimesh,
      fixedDt: PHYSICS_FIXED_DT,
    });
    this.inputBuffers = new Map(); // forkliftId -> InputBuffer<{t,s,l}>
    this.lastBroadcastTick = -1;
  }

  inputBuffer(forkliftId) {
    let buf = this.inputBuffers.get(forkliftId);
    if (!buf) {
      buf = new InputBuffer();
      this.inputBuffers.set(forkliftId, buf);
    }
    return buf;
  }

  upsertForklift(fl, { resetPose = false } = {}) {
    if (!fl?.id) return;
    const exists = this.sim.forklifts.has(fl.id);
    if (exists && !resetPose) {
      this.sim.setForkliftDriver(fl.id, fl.driverId || fl.ownerId || "");
      if (!fl.driverId && !fl.ownerId) {
        // Clear stale held throttle when a driver exits!
        const buf = this.inputBuffers.get(fl.id);
        if (buf) buf.set(this.sim.tick, { t: 0, s: 0, l: 0 });
      }
      return;
    }
    const orientation =
      Number.isFinite(fl.qx) &&
      Number.isFinite(fl.qy) &&
      Number.isFinite(fl.qz) &&
      Number.isFinite(fl.qw) &&
      Math.hypot(fl.qx, fl.qy, fl.qz, fl.qw) >= 0.5
        ? { x: fl.qx, y: fl.qy, z: fl.qz, w: fl.qw }
        : null;
    this.sim.addForklift({
      id: fl.id,
      position: {
        x: roundNum(fl.x),
        y: Math.max(this.sim.groundY, roundNum(fl.y)),
        z: roundNum(fl.z),
      },
      yaw: roundNum(fl.yaw),
      orientation,
      linearVelocity: {
        x: roundNum(fl.velocityX),
        y: roundNum(fl.velocityY),
        z: roundNum(fl.velocityZ),
      },
      angularVelocity: {
        x: roundNum(fl.angularVelocityX),
        y: roundNum(fl.angularVelocityY),
        z: roundNum(fl.angularVelocityZ),
      },
      forkLift: roundNum(fl.lift),
      steeringAngle: roundNum(fl.steering),
      wheelRoll: roundNum(fl.wheelRoll),
      driverId: fl.driverId || fl.ownerId || "",
    });
    this.inputBuffer(fl.id);
  }

  removeForklift(id) {
    this.sim.removeForklift(id);
    this.inputBuffers.delete(id);
  }

  upsertCrate(cr, { resetPose = false } = {}) {
    if (!cr?.id) return;
    if (this.sim.crates.has(cr.id) && !resetPose) return;
    const orientation =
      Number.isFinite(cr.qx) &&
      Number.isFinite(cr.qy) &&
      Number.isFinite(cr.qz) &&
      Number.isFinite(cr.qw) &&
      Math.hypot(cr.qx, cr.qy, cr.qz, cr.qw) >= 0.5
        ? { x: cr.qx, y: cr.qy, z: cr.qz, w: cr.qw }
        : null;
    this.sim.addCrate({
      id: cr.id,
      position: {
        x: roundNum(cr.x),
        y: Number.isFinite(cr.y) ? cr.y : 0.51,
        z: roundNum(cr.z),
      },
      orientation,
      linearVelocity: {
        x: roundNum(cr.velocityX),
        y: roundNum(cr.velocityY),
        z: roundNum(cr.velocityZ),
      },
      angularVelocity: {
        x: roundNum(cr.angularVelocityX),
        y: roundNum(cr.angularVelocityY),
        z: roundNum(cr.angularVelocityZ),
      },
      style: cr.style || "standard",
    });
  }

  removeCrate(id) {
    this.sim.removeCrate(id);
  }

  applyClientInput({ forkliftId, endTick, items }) {
    if (!this.sim.forklifts.has(forkliftId)) return;
    if (!Number.isInteger(endTick) || !Array.isArray(items) || items.length === 0) {
      return;
    }
    const sanitizedItems = items.slice(0, 12).map((item) => {
      if (item === "a" || item === "s") return item;
      if (item && typeof item === "object" && "v" in item) {
        return { v: sanitizeCompactInput(item.v) };
      }
      return { v: sanitizeCompactInput(item) };
    });
    const buf = this.inputBuffer(forkliftId);
    applyInputMessage(
      buf,
      { endTick, items: sanitizedItems },
      { defaultValue: ZERO_INPUT },
    );
  }

  stepOnce() {
    const nextTick = this.sim.tick + 1;
    const stepInputs = new Map();
    for (const [id, fl] of this.sim.forklifts.entries()) {
      if (!fl.driverId) {
        stepInputs.set(id, { throttle: 0, steering: 0, lift: 0 });
        continue;
      }
      const buf = this.inputBuffers.get(id);
      const compact = buf ? buf.predict(nextTick, PHYSICS_FIXED_DT) : null;
      stepInputs.set(id, compactToStepInput(compact));
    }

    this.sim.step(stepInputs);

    // Lightyear server cleanup: keep newest ticks for 5-tick redundant rebroadcast
    // and preserve latest anchor via `popKeepingLast`.
    const pruneTick = this.sim.tick - 12;
    for (const buf of this.inputBuffers.values()) {
      buf.popKeepingLast(pruneTick);
    }
  }

  serializeState() {
    const forklifts = [];
    const inputs = {};
    for (const id of [...this.sim.forklifts.keys()].sort()) {
      const p = this.sim.getForkliftPose(id);
      if (!p) continue;
      forklifts.push({
        id: p.id,
        driverId: p.driverId || "",
        p: [p.position.x, p.position.y, p.position.z],
        r: [p.rotation.x, p.rotation.y, p.rotation.z, p.rotation.w],
        lv: [p.linearVelocity.x, p.linearVelocity.y, p.linearVelocity.z],
        av: [p.angularVelocity.x, p.angularVelocity.y, p.angularVelocity.z],
        lift: p.forkLift,
        targetLift: p.targetLift,
        steer: p.steeringAngle,
        roll: p.wheelRoll,
        yaw: p.yaw,
      });
      if (p.driverId) {
        const buf = this.inputBuffers.get(id);
        if (buf && !buf.isEmpty()) {
          inputs[id] = encodeInputMessage(buf, this.sim.tick, {
            redundancy: DEFAULT_INPUT_REDUNDANCY,
          });
        }
      }
    }

    const crates = [];
    for (const id of [...this.sim.crates.keys()].sort()) {
      const c = this.sim.getCratePose(id);
      if (!c) continue;
      crates.push({
        id: c.id,
        style: c.style || "standard",
        p: [c.position.x, c.position.y, c.position.z],
        r: [c.rotation.x, c.rotation.y, c.rotation.z, c.rotation.w],
        lv: [c.linearVelocity.x, c.linearVelocity.y, c.linearVelocity.z],
        av: [c.angularVelocity.x, c.angularVelocity.y, c.angularVelocity.z],
        carrier: c.supportedByForkliftId || "",
        sleeping: Boolean(c.sleeping),
      });
    }

    return {
      event: "state",
      worldId: this.worldId,
      tick: this.sim.tick,
      forklifts,
      crates,
      inputs,
    };
  }

  dispose() {
    this.sim.dispose();
    this.inputBuffers.clear();
  }
}

const rooms = new Map();
let loopTimer = null;
let lastLoopMs = 0;
let accumulatorMs = 0;
let shuttingDown = false;

function getOrCreateRoom(worldId) {
  let room = rooms.get(worldId);
  if (!room) {
    room = new WorldRoom(worldId);
    rooms.set(worldId, room);
  }
  return room;
}

function hasActiveRooms() {
  for (const room of rooms.values()) {
    if (room.active) return true;
  }
  return false;
}

function stopLoop() {
  if (loopTimer !== null) {
    clearTimeout(loopTimer);
    loopTimer = null;
  }
  accumulatorMs = 0;
}

function runTickLoop() {
  loopTimer = null;
  if (shuttingDown || !hasActiveRooms()) {
    accumulatorMs = 0;
    return;
  }

  const now = performance.now();
  const elapsed = Math.min(100, Math.max(0, now - lastLoopMs));
  lastLoopMs = now;
  accumulatorMs += elapsed;

  let steps = 0;
  while (accumulatorMs >= FIXED_DT_MS && steps < MAX_CATCHUP_TICKS_PER_WAKE) {
    accumulatorMs -= FIXED_DT_MS;
    steps += 1;
    for (const room of rooms.values()) {
      if (!room.active) continue;
      room.stepOnce();
      if (room.sim.tick - room.lastBroadcastTick >= BROADCAST_STRIDE_TICKS) {
        room.lastBroadcastTick = room.sim.tick;
        sendEvent(room.serializeState());
      }
    }
  }
  if (accumulatorMs > FIXED_DT_MS * MAX_CATCHUP_TICKS_PER_WAKE) {
    accumulatorMs = 0;
  }

  const nextDelay = Math.max(1, Math.floor(FIXED_DT_MS - accumulatorMs));
  loopTimer = setTimeout(runTickLoop, nextDelay);
}

function ensureLoopRunning() {
  if (shuttingDown || loopTimer !== null || !hasActiveRooms()) return;
  lastLoopMs = performance.now();
  accumulatorMs = 0;
  loopTimer = setTimeout(runTickLoop, Math.floor(FIXED_DT_MS));
}

function handleCommand(cmd) {
  if (!cmd || typeof cmd !== "object") return;
  const worldId = String(cmd.worldId || "");
  switch (cmd.op) {
    case "world_active": {
      if (!worldId) return;
      const room = getOrCreateRoom(worldId);
      room.active = Boolean(cmd.active);
      if (Array.isArray(cmd.forklifts)) {
        const keep = new Set();
        for (const fl of cmd.forklifts) {
          if (!fl?.id) continue;
          keep.add(fl.id);
          room.upsertForklift(fl, { resetPose: false });
        }
        for (const existingId of [...room.sim.forklifts.keys()]) {
          if (!keep.has(existingId)) room.removeForklift(existingId);
        }
      }
      if (Array.isArray(cmd.crates)) {
        const keep = new Set();
        for (const cr of cmd.crates) {
          if (!cr?.id) continue;
          keep.add(cr.id);
          room.upsertCrate(cr, { resetPose: false });
        }
        for (const existingId of [...room.sim.crates.keys()]) {
          if (!keep.has(existingId)) room.removeCrate(existingId);
        }
      }
      if (room.active) {
        sendEvent(room.serializeState());
        room.lastBroadcastTick = room.sim.tick;
        ensureLoopRunning();
      } else if (!hasActiveRooms()) {
        stopLoop();
      }
      break;
    }
    case "upsert_forklift": {
      if (!worldId || !cmd.forklift) return;
      const room = getOrCreateRoom(worldId);
      room.upsertForklift(cmd.forklift, { resetPose: Boolean(cmd.resetPose) });
      break;
    }
    case "remove_forklift": {
      const room = rooms.get(worldId);
      if (room && cmd.id) room.removeForklift(cmd.id);
      break;
    }
    case "upsert_crate": {
      if (!worldId || !cmd.crate) return;
      const room = getOrCreateRoom(worldId);
      room.upsertCrate(cmd.crate, { resetPose: Boolean(cmd.resetPose) });
      break;
    }
    case "remove_crate": {
      const room = rooms.get(worldId);
      if (room && cmd.id) room.removeCrate(cmd.id);
      break;
    }
    case "input": {
      const room = rooms.get(worldId);
      if (!room) return;
      room.applyClientInput(cmd);
      break;
    }
    case "step_now": {
      // Deterministic synchronous stepping helper for automated tests.
      const room = rooms.get(worldId);
      if (!room) return;
      const count = Math.max(1, Math.min(120, Math.floor(Number(cmd.ticks) || 1)));
      for (let i = 0; i < count; i += 1) {
        room.stepOnce();
      }
      room.lastBroadcastTick = room.sim.tick;
      sendEvent(room.serializeState());
      break;
    }
    case "shutdown":
      shutdown();
      break;
    default:
      break;
  }
}

function shutdown() {
  if (shuttingDown) return;
  shuttingDown = true;
  stopLoop();
  for (const room of rooms.values()) {
    room.dispose();
  }
  rooms.clear();
  process.exit(0);
}

async function main() {
  const RAPIER = await initRapier();
  sendEvent({ event: "ready", version: RAPIER.version() });

  const rl = readline.createInterface({
    input: process.stdin,
    crlfDelay: Infinity,
  });
  rl.on("line", (line) => {
    const trimmed = line.trim();
    if (!trimmed) return;
    try {
      handleCommand(JSON.parse(trimmed));
    } catch (err) {
      process.stderr.write(`[physics-worker] bad command: ${err.message}\n`);
    }
  });
  rl.on("close", shutdown);
  process.on("SIGTERM", shutdown);
  process.on("SIGINT", shutdown);
}

main().catch((err) => {
  process.stderr.write(`[physics-worker] fatal: ${err.stack || err.message}\n`);
  process.exit(1);
});
