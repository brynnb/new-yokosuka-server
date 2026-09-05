// Integration rehearsal on disposable clones of a stopped, private legacy DB.
// SOURCE_DB is never modified. Requires a local PostgreSQL Docker container.
import fs from 'node:fs';
import {execFileSync,spawnSync} from 'node:child_process';
import {fileURLToPath} from 'node:url';
import path from 'node:path';
import assert from 'node:assert/strict';

const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),'..');
const [container,source]=process.argv.slice(2);
if(!container||!source||!/^\w+$/.test(source))throw Error('Usage: node tools/test_legacy_upgrade.mjs LOCAL_POSTGRES_CONTAINER SOURCE_DB');
const run=(db,sql)=>spawnSync('docker',['exec','-i',container,'psql','-X','-U','postgres','-d',db,'-At','-v','ON_ERROR_STOP=1'],{input:sql,encoding:'utf8',maxBuffer:8*1024*1024});
const ok=(db,sql)=>{const r=run(db,sql);if(r.status!==0)throw Error(r.stderr);return r.stdout.trim();};
const upgrade=fs.readFileSync(path.join(root,'deploy/upgrade-legacy.sql'),'utf8');
const fingerprint=fs.readFileSync(path.join(root,'deploy/legacy-upgrade/schema-fingerprint.sql'),'utf8');
const sourceFingerprint=ok(source,fingerprint);
const expectedFingerprint=upgrade.match(/schema_fingerprint\(\) <> '([a-f0-9]+)'/)[1];
assert.equal(sourceFingerprint,expectedFingerprint,'Source must be the supported legacy schema');
const originalCounts=ok(source,'SELECT (SELECT count(*) FROM accounts), (SELECT count(*) FROM characters);');
for(const scenario of ['success','schema-drift','data-corruption','sequence-corruption']){
  const db=`ny_upgrade_test_${process.pid}_${scenario.replaceAll('-','_')}`;
  ok('postgres',`CREATE DATABASE ${db} TEMPLATE ${source};`);
  try {
    let script=upgrade;
    if(scenario==='schema-drift')ok(db,'ALTER TABLE characters ADD COLUMN unexpected text;');
    if(scenario==='data-corruption')script=script.replace('DO $verify$',"UPDATE public.characters SET yen=yen+1;\nDO $verify$");
    if(scenario==='sequence-corruption')script=script.replace('DO $verify$',"ALTER SEQUENCE public.characters_id_seq RESTART WITH 999999;\nDO $verify$");
    const result=run(db,script);
    if(scenario==='success'){
      assert.equal(result.status,0,result.stderr);
      assert.equal(ok(db,'SELECT (SELECT count(*) FROM accounts), (SELECT count(*) FROM characters);'),originalCounts);
      assert.equal(ok(db,"SELECT count(*) FROM schema_migrations WHERE version='001_baseline.sql'"),'1');
      const again=run(db,upgrade);assert.notEqual(again.status,0,'Repeat must be rejected');
      assert.match(again.stderr,/already upgraded/);
    }else{
      assert.notEqual(result.status,0,'Fault must abort the upgrade');
      assert.match(result.stderr,scenario==='schema-drift'?/Legacy schema differs/:scenario==='data-corruption'?/Existing data changed/:/identity sequence .* changed/);
      if(scenario==='schema-drift')ok(db,'ALTER TABLE characters DROP COLUMN unexpected;');
      // Dropped-column attnum gaps matter in general, but this test-only added
      // trailing column leaves all original attnums and definitions intact.
      assert.equal(ok(db,fingerprint),sourceFingerprint,'DDL must roll back');
      assert.equal(ok(db,"SELECT count(*) FROM schema_migrations WHERE version='001_baseline.sql'"),'0');
      assert.equal(ok(db,'SELECT (SELECT count(*) FROM accounts), (SELECT count(*) FROM characters);'),originalCounts);
    }
    console.log(`PASS ${scenario}`);
  } finally {ok('postgres',`DROP DATABASE ${db};`);}
}
console.log('All legacy upgrade integration checks passed; source database untouched.');
