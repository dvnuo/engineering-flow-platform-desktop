#!/bin/bash
# Round 7, step 1: main7.js's S, R and M3 cases and round 4's N2 C2 M A5 I2 I4 L2, on the changed page (BASE given).
cd /tmp/claude-0/s/257449811208/scratchpad/mergecheck6
for group in "S1 S2 S3 S4 S5" "S2 S3" "S6a S6b S6c S6d" "S7 S7b S8 S8b" "S9 S10" "R1 R2 M3" "N2 C2 M A5" "I2 I4 L2"; do
  echo "##### $group"
  timeout 900 node main7.js $group 2>&1
  echo "##### exit $? ($group)"
done
echo "##### ALL DONE"
