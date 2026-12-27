#!/usr/bin/env node
// Runs the factbed binary, which is in a package of its own for each platform.
// npm installs only the one that fits this computer.
"use strict";

const { spawnSync } = require("node:child_process");

const name = `@factbed/cli-${process.platform}-${process.arch}`;
const file = process.platform === "win32" ? "factbed.exe" : "factbed";

let binary;
try {
  binary = require.resolve(`${name}/bin/${file}`);
} catch {
  console.error(
    `factbed: ${name} is not installed. If you install without optional dependencies, allow them and install @factbed/cli again.\n` +
      "If there is no such package, there is no build for this computer: https://github.com/factbed/cli/releases",
  );
  process.exit(1);
}

const result = spawnSync(binary, process.argv.slice(2), { stdio: "inherit" });
if (result.error) {
  console.error(`factbed: ${result.error.message}`);
  process.exit(1);
}
if (result.signal) {
  process.kill(process.pid, result.signal);
} else {
  process.exit(result.status);
}
