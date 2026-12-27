#!/usr/bin/env node
// Runs the factbed binary, which is in a package of its own for each platform.
// npm installs only the one that fits this computer.
"use strict";

const { spawn } = require("node:child_process");
const { constants } = require("node:os");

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

// Whoever stops this script means the binary. On Windows the console tells the
// binary itself, and a signal from here would end it at once.
const signals = ["SIGINT", "SIGTERM", "SIGHUP"];
for (const signal of signals) {
  process.on(signal, () => {
    if (process.platform !== "win32") child.kill(signal);
  });
}

const child = spawn(binary, process.argv.slice(2), { stdio: "inherit" });
child.on("error", (error) => {
  console.error(`factbed: ${error.message}`);
  process.exit(1);
});
child.on("exit", (code, signal) => {
  if (!signal) process.exit(code);
  // End the way the binary did. The exit code is for a signal that Node
  // ignores, such as SIGPIPE.
  process.exitCode = 128 + constants.signals[signal];
  for (const name of signals) process.removeAllListeners(name);
  process.kill(process.pid, signal);
});
