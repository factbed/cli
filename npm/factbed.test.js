// Runs the launcher with a shell script in place of the binary.
"use strict";

const assert = require("node:assert");
const { spawn, spawnSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { test } = require("node:test");

const options = { skip: process.platform === "win32" && "needs a shell script", timeout: 20_000 };

// install returns the path of a launcher whose binary is the script.
function install(t, script) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "factbed-launcher"));
  t.after(() => fs.rmSync(dir, { recursive: true }));
  const scope = path.join(dir, "node_modules", "@factbed");
  const launcher = path.join(scope, "cli", "bin", "factbed.js");
  const binary = path.join(scope, `cli-${process.platform}-${process.arch}`, "bin", "factbed");
  for (const file of [launcher, binary]) fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.copyFileSync(path.join(__dirname, "factbed.js"), launcher);
  fs.writeFileSync(binary, `#!/bin/sh\n${script}\n`, { mode: 0o755 });
  return launcher;
}

test("passes on the arguments, the output and the exit code", options, (t) => {
  const launcher = install(t, 'echo "$2"; exit 7');
  const result = spawnSync(process.execPath, [launcher, "a", "b c"], { encoding: "utf8" });
  assert.deepStrictEqual([result.status, result.stdout], [7, "b c\n"]);
});

for (const signal of ["SIGINT", "SIGTERM", "SIGHUP"]) {
  test(`passes ${signal} on to the binary and waits for it`, options, async (t) => {
    const launcher = install(t, `trap 'echo stopped; exit 9' ${signal.slice(3)}\necho ready\nfor i in 1 2 3 4 5 6 7 8 9 10; do sleep 0.2; done`);
    const child = spawn(process.execPath, [launcher], { stdio: ["ignore", "pipe", "inherit"] });
    let out = "";
    child.stdout.on("data", (data) => {
      out += data;
      if (out === "ready\n") child.kill(signal);
    });
    const code = await new Promise((resolve) => child.on("close", resolve));
    assert.deepStrictEqual([code, out], [9, "ready\nstopped\n"]);
  });
}

test("ends the way the binary did when a signal ended it", options, (t) => {
  const term = spawnSync(process.execPath, [install(t, "kill -TERM $$")]);
  assert.strictEqual(term.signal, "SIGTERM");
  // Node ignores this one, so it can only be an exit code
  const pipe = spawnSync(process.execPath, [install(t, "kill -PIPE $$")]);
  assert.strictEqual(pipe.status, 141);
});
