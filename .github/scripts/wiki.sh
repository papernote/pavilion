#!/usr/bin/env bash
# Usage: wiki.sh <wiki clone>. Replaces every wiki page with the pages in docs.
set -euo pipefail

wiki=$(realpath "$1")
[[ -d $wiki/.git ]] || { echo "$1 is not a wiki clone" >&2; exit 1; }
cd "$(dirname "$0")/../../docs"

repo=${GITHUB_REPOSITORY:-papernote/pavilion}
url=https://github.com/$repo

page_name() {
  [[ $1 == README.md ]] && echo Home || sed '1!d;s/^# //;s/ /-/g' "$1"
}

links=(-e "s#\]\(\.\./#]($url/blob/main/#g" -e "s#src=\"images/#src=\"https://raw.githubusercontent.com/$repo/main/docs/images/#g")
for file in *.md; do
  links+=(-e "s@\]\(${file/./\\.}([)#])@]($url/wiki/$(page_name "$file")\1@g")
done

find "$wiki" -mindepth 1 -maxdepth 1 ! -name .git -exec rm -rf {} +
for file in *.md; do
  # The wiki already shows the page name as a title.
  sed -E '1,2d' "$file" | sed -E "${links[@]}" > "$wiki/$(page_name "$file").md"
done

{
  echo "**[Home]($url/wiki)**"
  sed -nE 's/^## (.*)/\n### \1\n/p; s/^\| (\[[^]]*\]\([^)]*\)) \|.*/* \1/p; s/^See (\[.*\))\.$/* \1/p' README.md | sed -E "${links[@]}"
} > "$wiki/_Sidebar.md"
echo "This wiki is generated from [docs]($url/tree/main/docs). Edits made here are overwritten." > "$wiki/_Footer.md"
