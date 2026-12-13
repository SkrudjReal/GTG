#!/bin/sh
set -eu
cd "$(git rev-parse --show-toplevel)"
removed=0
if [ -f tests-manifest.txt ]; then
	while IFS= read -r file; do
		case "$file" in
		'' | \#*) continue ;;
		esac
		if [ -e "$file" ]; then
			rm -rf "$file"
			removed=$((removed + 1))
		fi
	done < tests-manifest.txt
fi
for extra in tests-manifest.txt RESTORE.md restore-tests.sh; do
	if [ -e "$extra" ]; then
		rm -f "$extra"
		removed=$((removed + 1))
	fi
done
find . -type d -empty -not -path './.git*' -delete 2>/dev/null || true
go build ./... >/dev/null 2>&1
go vet ./... >/dev/null 2>&1
printf 'strip-tests: removed %d files, build and vet clean\n' "$removed"
printf 'strip-tests: tests live on the tests branch; run scripts/restore-tests.sh to bring them back\n'
