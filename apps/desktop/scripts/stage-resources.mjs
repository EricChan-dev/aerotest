import * as fs from "node:fs";
import * as path from "node:path";
import { fileURLToPath } from "node:url";

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);

const desktopRoot = path.resolve(__dirname, "..");
const repoBinDir = path.resolve(desktopRoot, "../../bin");
const targetBinDir = path.join(desktopRoot, "resources", "bin");

const ext = process.platform === "win32" ? ".exe" : "";
const binaries = [`aerotest-server${ext}`, `aerotest-agent${ext}`];

fs.mkdirSync(targetBinDir, { recursive: true });

for (const binName of binaries) {
  const srcPath = path.join(repoBinDir, binName);
  if (!fs.existsSync(srcPath)) {
    console.error(
      `[stage-resources] Missing binary: ${srcPath}. Run 'make build' from repository root first.`
    );
    process.exit(1);
  }

  const dstPath = path.join(targetBinDir, binName);
  fs.copyFileSync(srcPath, dstPath);
  if (process.platform !== "win32") {
    fs.chmodSync(dstPath, 0o755);
  }
  const sizeMiB = (fs.statSync(dstPath).size / (1024 * 1024)).toFixed(2);
  console.log(`[stage-resources] Staged ${binName} (${sizeMiB} MiB) -> ${dstPath}`);
}
