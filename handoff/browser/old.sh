#!/bin/bash
# Round 7: the failures of the changed page, and the earlier findings, on the page without the change (BASE=5192).
cd /tmp/claude-0/s/257449811208/scratchpad/mergecheck6
export BASE=http://localhost:5192/ TAG=old-
for group in "S7b" "S2 S3 S10" "S6c S6d"; do
  echo "##### main7 $group"
  timeout 900 node main7.js $group 2>&1
  echo "##### exit $? (main7 $group)"
done
for group in "X1 X1b X1c X1d" "X2 X2b X3 X3b" "X4 X4b X4c" "X5 X5b X5c" "X6 X7"; do
  echo "##### main8 $group"
  timeout 900 node main8.js $group 2>&1
  echo "##### exit $? (main8 $group)"
done
echo "##### ALL DONE"
