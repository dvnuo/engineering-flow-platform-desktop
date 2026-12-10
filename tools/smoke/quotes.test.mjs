// node --test tools/smoke/quotes.test.mjs
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { cleanQuote, mergeQuotes, serializeQuotes, splitQuotes, withQuote } from '../../frontend/src/quotes.ts';

const back = (text, quotes) => splitQuotes(serializeQuotes(text, quotes));

test('quotes go before what was written, and come back from there', () => {
  assert.equal(serializeQuotes('Does it keep the status?', ['It gives up after the third try.']), '> It gives up after the third try.\n\nDoes it keep the status?');
  assert.deepEqual(back('Does it keep the status?', ['It gives up after the third try.']), { text: 'Does it keep the status?', quotes: ['It gives up after the third try.'] });
  assert.deepEqual(back('both?', ['one', 'two\n\nwith a blank line', '> a quote in a quote']), { text: 'both?', quotes: ['one', 'two\n\nwith a blank line', '> a quote in a quote'] });
  assert.deepEqual(back('line one\n\n> not at the start\n\nline three', ['q']), { text: 'line one\n\n> not at the start\n\nline three', quotes: ['q'] });
});

test('nothing quoted leaves the text as it is', () => {
  assert.equal(serializeQuotes('  as typed \n', []), '  as typed \n');
  assert.deepEqual(splitQuotes('no quote\n\n> only later'), { text: 'no quote\n\n> only later', quotes: [] });
  assert.deepEqual(splitQuotes(''), { text: '', quotes: [] });
});

test('quotes alone are a message', () => {
  assert.equal(serializeQuotes('  ', ['one', 'two']), '> one\n\n> two');
  assert.deepEqual(back('', ['one', 'two']), { text: '', quotes: ['one', 'two'] });
});

test('a command keeps the first place: what is quoted follows its words', () => {
  assert.equal(serializeQuotes('/review the retries ', ['one', 'two']), '/review the retries\n\n> one\n\n> two');
  assert.deepEqual(back('/review the retries', ['one', 'two']), { text: '/review the retries', quotes: ['one', 'two'] });
  assert.deepEqual(back('/review', ['only a quote']), { text: '/review', quotes: ['only a quote'] });
  // Words of the command that are a quote themselves, with no blank line before them, stay words.
  assert.deepEqual(splitQuotes('/review\n> typed'), { text: '/review\n> typed', quotes: [] });
  assert.deepEqual(splitQuotes('/review the retries'), { text: '/review the retries', quotes: [] });
});

test('a quote the words run on from was typed, and stays among them', () => {
  assert.deepEqual(splitQuotes('> typed\nand its next line'), { text: '> typed\nand its next line', quotes: [] });
  assert.deepEqual(splitQuotes('> ours\n\n> typed\nand on'), { text: '> typed\nand on', quotes: ['ours'] });
});

test('what was sent before quotes had cards reads the same', () => {
  // 0.49.0 wrote the quote into the box, with a blank line after it.
  assert.deepEqual(splitQuotes('> First line\n>\n> Second line\n\nwhat about this?'), { text: 'what about this?', quotes: ['First line\n\nSecond line'] });
  assert.deepEqual(splitQuotes('> quoted\r\n\r\nwords'), { text: 'words', quotes: ['quoted'] });
  assert.deepEqual(splitQuotes('> quoted\n\n\n\nwords'), { text: 'words', quotes: ['quoted'] });
  assert.deepEqual(splitQuotes('>\n\nwords'), { text: 'words', quotes: [] });
});

test('a line that begins with ">" and no space is no quote', () => {
  assert.deepEqual(splitQuotes('>100ms on every request, is that expected?'), { text: '>100ms on every request, is that expected?', quotes: [] });
  assert.deepEqual(splitQuotes('/review\n\n>5 items'), { text: '/review\n\n>5 items', quotes: [] });
  assert.deepEqual(splitQuotes('> ours\n\n>100ms?'), { text: '>100ms?', quotes: ['ours'] });
});

test('quoted code keeps the spaces its first line begins with', () => {
  assert.equal(cleanQuote('\n  \n    if (tries > 3) {\n      return\n    }\n'), '    if (tries > 3) {\n      return\n    }');
  assert.deepEqual(back('why?', ['    if (tries > 3) {\n      return\n    }']), { text: 'why?', quotes: ['    if (tries > 3) {\n      return\n    }'] });
});

test('a quote is kept clean and once', () => {
  assert.equal(cleanQuote('\r\na\r\nb \r\n'), 'a\nb');
  assert.deepEqual(withQuote(undefined, 'one '), ['one']);
  assert.deepEqual(withQuote(['one'], 'one\n'), ['one']);
  assert.deepEqual(withQuote(['one'], '  '), ['one']);
  assert.deepEqual(withQuote(['one'], 'two'), ['one', 'two']);
  assert.deepEqual(mergeQuotes(['a', 'b'], undefined, ['b', 'c']), ['a', 'b', 'c']);
});
