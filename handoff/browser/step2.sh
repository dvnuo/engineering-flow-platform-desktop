#!/bin/bash
# Round 7, step 2: own cases X1..X7 (main8.js) on the page at BASE.
cd /tmp/claude-0/s/257449811208/scratchpad/mergecheck6
for group in "X1 X1b X1c X1d" "X2 X2b X3 X3b" "X4 X4b X4c" "X5 X5b X5c" "X6 X7"; do
  echo "##### $group"
  timeout 900 node main8.js $group 2>&1
  echo "##### exit $? ($group)"
done
echo "##### ALL DONE"
