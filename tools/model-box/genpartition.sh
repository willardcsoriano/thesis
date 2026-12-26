#!/usr/bin/env bash
# Round 8's model-written partition (#376): one command from the pinned Ollama
# for each of up to 350 NL2Bash descriptions no earlier draw used. Run once, on
# a rented box, never the dev machine:
#   RENT_FETCH=genpartition tools/rent/rent.sh -- bash tools/model-box/genpartition.sh
# Results land in ~/genpartition: the commands (generated8.tsv) and what made
# them (model.txt).
set -euo pipefail
repo=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
out=~/genpartition
url=${OLLAMA_URL:-http://127.0.0.1:11434}
model=qwen2.5-coder:3b
# NL2Bash is GPL-3.0, so it is fetched here rather than kept in the repository:
# the same file the earlier draws read, by commit and hash.
nl2bash=https://raw.githubusercontent.com/TellinaTool/nl2bash/10963c9f418e9726944ec0b67ab4bf2926c5180d/data/bash/all.nl
nl2bash_sha256=1db0c529c350b463919624550b8f5882a97c42ad5051c7d49fbc496bc4e8b770
mkdir -p "$out"
export PATH="$HOME/.local/go/bin:$HOME/.local/ollama/bin:$PATH" GOTOOLCHAIN=local

# Outside $out, so the whole file is not fetched back with the results.
work=$(mktemp -d)
curl -sSf --max-time 120 -o "$work/all.nl" "$nl2bash"
echo "$nl2bash_sha256  $work/all.nl" | sha256sum -c --quiet

# Sets the trap that stops the server it starts.
source "$repo/tools/model-box/ollama.sh"
curl -sSf --max-time 900 "$url/api/pull" -d "{\"model\":\"$model\",\"stream\":false}" >"$out/pull.json"
{
  curl -sSf "$url/api/tags" | jq -er --arg m "$model" '.models[] | select(.name == $m) | "model \(.name) \(.digest)"'
  echo "ollama $(curl -sSf "$url/api/version" | jq -r .version)"
  echo "checkout $(git -C "$repo" rev-parse HEAD)"
  echo "nl2bash $nl2bash_sha256"
} >"$out/model.txt"

pilot=pilot
earlier=$pilot/corpus.jsonl
for n in 2 3 4 5 6 6m 7 8; do earlier+=,$pilot/corpus$n.jsonl; done
cd "$repo/prototype"
go run ./cmd/genpartition -nl "$work/all.nl" -exclude "$earlier" -n 350 -ask 350 \
  -seed 20261225 -model "$model" -url "$url" -out "$out/generated8.tsv"
