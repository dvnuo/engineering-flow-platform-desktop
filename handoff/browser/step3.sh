#!/bin/bash
# Round 7, step 3: the earlier suite once, on the page at BASE (REPO: that page's copied folder, with tools/smoke).
cd /tmp/claude-0/s/257449811208/scratchpad/mergecheck6
for s in "smoke1" "queue2" "queue-extra" "main1" "main2" "main3 M3" "main3 M4a" "main3 M4b" "main4" "main5" "main6" "perm1" "smoke5"; do
  set -- $s
  echo "##### $s"
  timeout 1700 node $1.js "${@:2}" 2>&1
  echo "##### exit $? ($s)"
done
echo "##### ALL DONE"
