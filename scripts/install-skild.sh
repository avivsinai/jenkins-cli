#!/usr/bin/env bash
set -euo pipefail

version=0.13.1
# The SHA-512 digest is the hex form of npm's published SRI value.
expected_sha512=$(node -e 'process.stdout.write(Buffer.from("Vki0dO8aYZKm8BfnWuR35a4QFASUX8OwfHoJF5klCowferqEpe21jnMp2kWVC/ZEZRkR5Y0rwGzQBNYuSOLVwg==", "base64").toString("hex"))')
archive="${RUNNER_TEMP}/skild-${version}.tgz"
mkdir -p "$RUNNER_TEMP"
curl --fail --silent --show-error --location \
  "https://registry.npmjs.org/skild/-/skild-${version}.tgz" --output "$archive"
node - "$archive" "$expected_sha512" <<'JS'
const crypto = require('node:crypto');
const fs = require('node:fs');
const actual = crypto.createHash('sha512').update(fs.readFileSync(process.argv[2])).digest('hex');
if (actual !== process.argv[3]) {
  throw new Error(`skild SHA-512 mismatch: expected ${process.argv[3]}, got ${actual}`);
}
JS
npm install -g "$archive"
