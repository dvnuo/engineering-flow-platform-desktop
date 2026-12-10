#!/bin/bash
# Round 9, stream A (head): every case of main7.js on the new page (5191).
cd /tmp/claude-0/s/257449811208/scratchpad/mergecheck6
export BASE=http://localhost:5195/
for group in "A1 A2 A3 A4 A5" "B1 B2 C1 C2 C3 C4 C5" "D1 D2 D3 E F" "G1 G2 H1 H3" "H2en H2hans H2hant" "I1 I2 I3 I4 J K" "L1 L2 L3 L4" "M M2 M3 N N2 Q" "S1 S2 S3 S4 S5" "S6a S6b S6c S6d" "S7 S7b S8 S8b" "S9 S10 R1 R2"; do
  echo "##### main7 $group"
  timeout 900 node main7.js $group 2>&1
  echo "##### exit $? (main7 $group)"
done
echo "##### ALL DONE"
