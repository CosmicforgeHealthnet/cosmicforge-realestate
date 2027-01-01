#!/usr/bin/env bash
# Generates the TypeScript and Dart clients of a public contract in a folder of
# their own and compiles them strictly. Nothing of it belongs to an application.
#   scripts/contracts/clients.sh <empty or earlier folder> [contract]
# Needs node, java, curl, unzip and python3 with pyyaml. Every tool is pinned.
set -euo pipefail
mkdir -p "$1"
out="$(cd "$1" && pwd)"
root="$(cd "$(dirname "$0")/../.." && pwd)"
contract="$root/${2:-contracts/public/openapi/marketplace.yaml}"

fetch() { # url, file, sha256
  [[ -f "$2" ]] || curl -fsSL --retry 4 -o "$2" "$1"
  echo "$3  $2" | sha256sum -c --quiet -
}
fetch https://repo1.maven.org/maven2/org/openapitools/openapi-generator-cli/7.14.0/openapi-generator-cli-7.14.0.jar "$out/generator.jar" e03186835022ca02da4aa95e3967b6a3b6d44c2e5f7606e6d5c22466f519c757
fetch https://storage.googleapis.com/dart-archive/channels/stable/release/3.9.2/sdk/dartsdk-linux-x64-release.zip "$out/dart.zip" ec22e81271582def81d3e10e2a555ae5d3d81c6951465a3d16cfc47938e9f92a
[[ -d "$out/dart-sdk" ]] || unzip -q "$out/dart.zip" -d "$out"

mkdir -p "$out/ts"
cd "$out/ts"
cat > package.json <<'J'
{"name": "contract-client-check", "version": "1.0.0", "private": true, "dependencies": {"openapi-fetch": "0.17.0", "openapi-typescript": "7.13.0", "typescript": "5.9.3"}}
J
npm install --silent --no-audit --no-fund
npx openapi-typescript "$contract" -o api.ts > /dev/null
# Uses nested fields of a request, of an answer and of an error.
cat > use.ts <<'T'
import createClient from "openapi-fetch";
import type { paths } from "./api";
const client = createClient<paths>({ baseUrl: "http://127.0.0.1" });
export async function probe(id: string): Promise<string> {
  const { data, error } = await client.GET("/api/v1/marketplace/projects/{id}", { params: { path: { id } } });
  if (error) return error.error.code;
  return data.data.id;
}
T
if [[ -z "${2:-}" ]]; then npx tsc --strict --noEmit --skipLibCheck false --module esnext --moduleResolution bundler --target es2022 --lib es2022,dom api.ts use.ts; else npx tsc --strict --noEmit --target es2022 api.ts; fi
echo "TypeScript compiles"

python3 "$root/scripts/contracts/client_view.py" "$contract" "$out/client.json"
rm -rf "$out/dart"
java -jar "$out/generator.jar" generate -i "$out/client.json" -g dart -o "$out/dart" --additional-properties=pubName=contract_client > "$out/generator.log" 2>&1 || { tail -30 "$out/generator.log"; exit 1; }
cd "$out/dart"
export PUB_CACHE="$out/pub"
"$out/dart-sdk/bin/dart" pub get > /dev/null
# Uses nested fields of an answer and reads a real form of an error.
mkdir -p bin
if [[ -z "${2:-}" ]]; then cat > bin/use.dart <<'D'
import 'package:contract_client/api.dart';

Future<String> probe(ApiClient client) async {
  final found = await PropertySearchApi(client).marketplaceGETPropertiesSearch(journey: 'RENT');
  return found!.data.items.map((p) => '${p.title} ${p.priceMinor ?? '-'} ${p.currency}').join();
}

void main() {
  final e = Error.fromJson({'error': {'code': 'SESSION_REVOKED', 'message': 'The session has ended.', 'request_id': 'x'}});
  if (e!.error.code != 'SESSION_REVOKED') throw StateError('the error was not read');
  probe;
}
D
else echo "import 'package:contract_client/api.dart'; void main() { Error; }" > bin/use.dart; fi
"$out/dart-sdk/bin/dart" analyze --no-fatal-warnings lib bin
"$out/dart-sdk/bin/dart" compile exe -o "$out/use" bin/use.dart > /dev/null
"$out/use"
echo "Dart compiles"
