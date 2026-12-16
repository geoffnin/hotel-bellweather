#!/bin/sh
# Downloads the dialogue matcher's embedding model, pinned to one revision and
# checked against known SHA-256 sums. Usage: scripts/fetch-model.sh [dir]
# The model is minishlab/potion-base-8M (MIT licence), about 30 MB.
set -eu
dir=${1:-models/potion-base-8M}
repo=minishlab/potion-base-8M
rev=bf8b056651a2c21b8d2565580b8569da283cab23
mkdir -p "$dir"
# sha256sum on Linux and Windows (Git Bash), shasum on a Mac.
sha256() { if command -v sha256sum >/dev/null; then sha256sum "$@"; else shasum -a 256 "$@"; fi; }
fetch() {
	name=$1 sum=$2
	if [ -f "$dir/$name" ] && echo "$sum  $dir/$name" | sha256 -c - >/dev/null 2>&1; then
		return
	fi
	curl -fsSL --retry 4 -o "$dir/$name.part" "https://huggingface.co/$repo/resolve/$rev/$name"
	echo "$sum  $dir/$name.part" | sha256 -c - >/dev/null || { echo "checksum mismatch for $name" >&2; rm -f "$dir/$name.part"; exit 1; }
	mv "$dir/$name.part" "$dir/$name"
}
fetch config.json 2a6ac0e9aaa356a68a5688070db78fc3a464fefe85d2f06a1905ce3718687553
fetch tokenizer.json e67e803f624fb4d67dea1c730d06e1067e1b14d830e2c2202569e3ef0f70bb50
fetch model.safetensors f65d0f325faadc1e121c319e2faa41170d3fa07d8c89abd48ca5358d9a223de2
echo "model ready in $dir"
