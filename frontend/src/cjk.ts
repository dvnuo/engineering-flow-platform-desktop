// CJK-friendly emphasis for markdown-it, the same rule the EFP Portal uses.
//
// CommonMark decides whether a run of `*` or `_` can open or close emphasis
// from the characters on either side of it. Chinese, Japanese and Korean text
// puts no space after the run and keeps its own punctuation inside it, so a
// bold label ending in a full-width colon and followed straight by the text
// renders as literal asterisks. This is the CJK-friendly amendment to the
// flanking rules (https://github.com/tats-u/markdown-cjk-friendly): a CJK
// character beside the run satisfies the "whitespace or punctuation" escape,
// and CJK punctuation inside the run does not demand one. Runs with no CJK
// character on either side parse exactly as before.

import type MarkdownItConstructor from 'markdown-it';

type MarkdownIt = InstanceType<typeof MarkdownItConstructor>;

/** The part of markdown-it's inline parser state this plugin reads. */
type InlineState = new (...args: never[]) => { src: string; posMax: number };

// Code points with East Asian Width W, F or H (Unicode 15.1), minus the emoji
// that are wide only for their emoji presentation, plus the Hangul script.
const CJK_RANGES: Array<[number, number]> = [
  [0x1100, 0x11ff], [0x2329, 0x232a], [0x2e80, 0x2ef3], [0x2f00, 0x2fd5],
  [0x2ff0, 0x31e3], [0x31ef, 0x3247], [0x3250, 0x4dbf], [0x4e00, 0xa4c6],
  [0xa960, 0xa97c], [0xac00, 0xd7a3], [0xd7b0, 0xd7fb], [0xf900, 0xfaff],
  [0xfe10, 0xfe19], [0xfe30, 0xfe6b], [0xff01, 0xffee], [0x16fe0, 0x16fe4],
  [0x16ff0, 0x16ff1], [0x17000, 0x187f7], [0x18800, 0x18cd5], [0x18d00, 0x18d08],
  [0x1aff0, 0x1b122], [0x1b132, 0x1b132], [0x1b150, 0x1b155], [0x1b164, 0x1b167],
  [0x1b170, 0x1b2fb], [0x20000, 0x3fffd],
];

export function isCjkCodePoint(cp: number): boolean {
  let lo = 0;
  let hi = CJK_RANGES.length - 1;
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    const range = CJK_RANGES[mid];
    if (cp < range[0]) hi = mid - 1;
    else if (cp > range[1]) lo = mid + 1;
    else return true;
  }
  return false;
}

// U+FE00..FE0F are the general-use variation selectors (U+FE0F asks for emoji
// presentation); U+E0100..E01EF are the ideographic ones.
function isVariationSelector(cp: number): boolean {
  return (cp >= 0xfe00 && cp <= 0xfe0f) || (cp >= 0xe0100 && cp <= 0xe01ef);
}

/** The code point that ends just before `index`, with its length in UTF-16 units. */
function codePointBefore(src: string, index: number): { cp: number; length: number } | null {
  if (index <= 0) return null;
  const low = src.charCodeAt(index - 1);
  if (low >= 0xdc00 && low <= 0xdfff && index >= 2) {
    const high = src.charCodeAt(index - 2);
    if (high >= 0xd800 && high <= 0xdbff) {
      return { cp: ((high - 0xd800) << 10) + (low - 0xdc00) + 0x10000, length: 2 };
    }
  }
  return { cp: low, length: 1 };
}

interface CharClass {
  ws: boolean;
  punct: boolean;
  cjk: boolean;
}

const WHITESPACE: CharClass = { ws: true, punct: false, cjk: false };
const PLAIN: CharClass = { ws: false, punct: false, cjk: false };

export function cjkFriendly(md: MarkdownIt): void {
  const PreviousState = md.inline.State as unknown as InlineState;
  const { isWhiteSpace, isMdAsciiPunct, isPunctChar } = md.utils;

  const isPunct = (cp: number) => isMdAsciiPunct(cp) || isPunctChar(String.fromCodePoint(cp));

  const classify = (cp: number): CharClass =>
    isWhiteSpace(cp) ? WHITESPACE : { ws: false, punct: isPunct(cp), cjk: isCjkCodePoint(cp) };

  // The character before `index`, read as a sequence: a variation selector
  // belongs to the character before it. The start of the line counts as
  // whitespace, as in CommonMark.
  function classifyBefore(src: string, index: number): CharClass {
    const unit = codePointBefore(src, index);
    if (!unit) return WHITESPACE;
    if (!isVariationSelector(unit.cp)) return classify(unit.cp);
    const base = codePointBefore(src, index - unit.length);
    if (!base) return PLAIN;
    if (unit.cp >= 0xe0100) return { ws: false, punct: false, cjk: true };
    if (unit.cp === 0xfe0f) return PLAIN;
    const punct = isPunct(base.cp);
    return { ws: false, punct, cjk: punct || isCjkCodePoint(base.cp) };
  }

  class CjkFriendlyState extends PreviousState {
    scanDelims(start: number, canSplitWord: boolean) {
      const src = this.src;
      const max = this.posMax;
      const marker = src.charCodeAt(start);
      let pos = start;
      while (pos < max && src.charCodeAt(pos) === marker) pos++;
      const count = pos - start;

      const prev = classifyBefore(src, start);
      const next = pos < max ? classify(src.codePointAt(pos)!) : WHITESPACE;
      const prevNonCjkPunct = prev.punct && !prev.cjk;
      const nextNonCjkPunct = next.punct && !next.cjk;

      // CommonMark's flanking rules with the amendment: a CJK neighbour on the
      // outside satisfies the "whitespace or punctuation" escape, and CJK
      // punctuation on the inside never needs it.
      const leftFlanking = !next.ws && (!nextNonCjkPunct || prev.ws || prev.punct || prev.cjk);
      const rightFlanking = !prev.ws && (!prevNonCjkPunct || next.ws || next.punct || next.cjk);

      return {
        can_open: leftFlanking && (canSplitWord || !rightFlanking || prev.punct),
        can_close: rightFlanking && (canSplitWord || !leftFlanking || next.punct),
        length: count,
      };
    }
  }

  md.inline.State = CjkFriendlyState as unknown as typeof md.inline.State;
}
