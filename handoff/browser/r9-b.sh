#!/bin/bash
# Round 9, stream B (head): every case of main8.js, then perm1, queue2, main1, main6, on the new page (5191).
cd /tmp/claude-0/s/257449811208/scratchpad/mergecheck6
export BASE=http://localhost:5195/ TAG=r9-head- REPO=/tmp/claude-0/s/257449811208/scratchpad/mergecheck6/head
for group in "X1 X1b X1c X1d" "X2 X2b X3 X3b" "X4 X4b X4c" "X5 X5b X5c X5d X5e X5f X5f2" "X6 X7"; do
  echo "##### main8 $group"
  timeout 900 node main8.js $group 2>&1
  echo "##### exit $? (main8 $group)"
done
for s in perm1 queue2 main1 main6; do
  echo "##### $s"
  timeout 1700 node $s.js 2>&1
  echo "##### exit $? ($s)"
done
echo "##### ALL DONE"
