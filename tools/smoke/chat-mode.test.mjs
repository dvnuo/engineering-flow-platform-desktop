// Run with Node 24: node --test tools/smoke/chat-mode.test.mjs
import assert from 'node:assert/strict';
import { test } from 'node:test';
import {
  computeCodeProposalDiff, computePlanDiff, diffStatsOf, extractProposedCodeBlocks,
  historyMode, isPlanFilePath, normalizePlanPath, planArtifactOfTurn, splitPlanSections,
} from '../../frontend/src/chatMode.ts';

const message = (agent, parts = [], extra = {}) => ({ id: 'msg_1', sessionId: 'ses_1', role: 'assistant', created: 1, completed: 2, agent, parts, ...extra });

test('legacy history defaults to build; the newest primary agent wins', () => {
  assert.equal(historyMode([]), 'build');
  assert.equal(historyMode([message(undefined)]), 'build');
  assert.equal(historyMode([message('build'), message('plan'), message('explore')]), 'plan');
  assert.equal(historyMode([message('plan'), message('build')]), 'build');
});

test('native transitions apply only after successful completion', () => {
  const exit = (status) => ({ id: 'p1', type: 'tool', tool: 'plan_exit', status });
  for (const status of ['running', 'error']) assert.equal(historyMode([message('plan', [exit(status)])]), 'plan');
  assert.equal(historyMode([message('plan', [exit('completed')])]), 'build');
  assert.equal(historyMode([message('build', [{ id: 'p2', type: 'tool', tool: 'plan_enter', status: 'completed' }])]), 'plan');
  assert.equal(historyMode([message('plan', [exit('completed')]), message('plan')]), 'plan');
});

test('plan paths normalize to shared /workspace/.opencode/plans/*.md', () => {
  assert.equal(isPlanFilePath('.opencode/plans/1700-refactor.md'), true);
  assert.equal(isPlanFilePath('/home/agent/.local/share/opencode/plans/1700-refactor.md'), true);
  assert.equal(isPlanFilePath('/workspace/src/main.go'), false);
  assert.equal(normalizePlanPath('/home/agent/.local/share/opencode/plans/1700-refactor.md', 'ses_1'), '/workspace/.opencode/plans/1700-refactor.md');
  assert.equal(normalizePlanPath('', 'ses_99'), '/workspace/.opencode/plans/ses_99.md');
});

test('planArtifactOfTurn detects both file-backed and reply-backed plans', () => {
  const user = { id: 'u1', sessionId: 'ses_1', role: 'user', created: 1, completed: 1, agent: 'plan', parts: [] };
  const fileReply = message('plan', [
    { id: 't1', type: 'tool', tool: 'write', status: 'completed', summary: '.opencode/plans/1700-auth.md' },
    { id: 'tx1', type: 'text', text: '# Auth Refactor Plan\n\n1. Inspect tokens\n2. Add tests' },
  ]);
  const fromFile = planArtifactOfTurn(user, [fileReply], 'ses_1');
  assert.equal(fromFile?.fromFile, true);
  assert.equal(fromFile?.path, '/workspace/.opencode/plans/1700-auth.md');
  assert.equal(fromFile?.title, 'Auth Refactor Plan');

  const inlineReply = message('plan', [
    { id: 'tx2', type: 'text', text: '# Inline Plan\n\n1. First step with enough detail to be a real plan.\n2. Second step to verify everything works end to end.' },
  ]);
  const fromInline = planArtifactOfTurn(user, [inlineReply], 'ses_1');
  assert.equal(fromInline?.fromFile, false);
  assert.equal(fromInline?.path, '/workspace/.opencode/plans/ses_1.md');
  assert.equal(fromInline?.title, 'Inline Plan');
});

test('splitPlanSections splits headings while keeping code fences intact', () => {
  const md = [
    '# Plan Overview',
    'Intro text',
    '```bash',
    '# comment inside code fence',
    'go test ./...',
    '```',
    '## Step 1: Backend',
    '- update hub.go',
  ].join('\n');
  const sections = splitPlanSections(md);
  assert.equal(sections.length, 2);
  assert.equal(sections[0].heading, 'Plan Overview');
  assert.equal(sections[0].startLine, 1);
  assert.equal(sections[0].endLine, 6);
  assert.equal(sections[1].heading, 'Step 1: Backend');
  assert.equal(sections[1].startLine, 7);
});

test('computePlanDiff produces unified diff hunks and line stats', () => {
  const before = '# Plan\n\n1. Old step\n2. Keep step\n';
  const after = '# Plan\n\n1. New step\n1b. Extra step\n2. Keep step\n';
  const diff = computePlanDiff(before, after, 1);
  assert.match(diff, /^@@ -\d+,\d+ \+\d+,\d+ @@/m);
  assert.match(diff, /-1\. Old step/);
  assert.match(diff, /\+1\. New step/);
  assert.match(diff, /\+1b\. Extra step/);
  assert.deepEqual(diffStatsOf(diff), { add: 2, del: 1 });
  assert.equal(computePlanDiff(before, before), '');
});

test('extractProposedCodeBlocks and computeCodeProposalDiff diff full files and function snippets against project files', () => {
  const planMd = [
    '# Demo FX Service Plan',
    '',
    '### 3.1 Configuration (`/workspace/demo-fx-service/config.json`)',
    'Add `tierSpreadsBps` and `auditLogPath` to `config.json`:',
    '```json',
    '{',
    '  "baseCurrency": "USD",',
    '  "defaultSpreadBps": 15,',
    '  "tierSpreadsBps": { "STANDARD": 15, "PREMIER": 8 },',
    '  "auditLogPath": "audit.json"',
    '}',
    '```',
    '',
    '### 3.2 Inverse Spot Rate Lookup (`/workspace/demo-fx-service/rates.py`)',
    'Update `get_spot_rate` in `rates.py`:',
    '```python',
    'def get_spot_rate(pair: str) -> float:',
    '    if pair in SPOT_RATES:',
    '        return SPOT_RATES[pair]',
    '    parts = pair.split("/")',
    '    if len(parts) == 2:',
    '        inverse = f"{parts[1]}/{parts[0]}"',
    '        if inverse in SPOT_RATES:',
    '            return round(1.0 / SPOT_RATES[inverse], 6)',
    '    raise ValueError(f"Unsupported currency pair: {pair}")',
    '```',
  ].join('\n');

  const proposals = extractProposedCodeBlocks(planMd);
  assert.equal(proposals.length, 2);
  assert.equal(proposals[0].path, '/workspace/demo-fx-service/config.json');
  assert.equal(proposals[1].path, '/workspace/demo-fx-service/rates.py');

  const currentConfig = [
    '{',
    '  "baseCurrency": "USD",',
    '  "defaultSpreadBps": 15',
    '}',
  ].join('\n');
  const configDiff = computeCodeProposalDiff(currentConfig, proposals[0]);
  assert.match(configDiff, /\+  "tierSpreadsBps":/);
  assert.match(configDiff, /\+  "auditLogPath": "audit\.json"/);

  const currentRates = [
    'SPOT_RATES = {',
    '    "EUR/USD": 1.0850,',
    '}',
    '',
    'def get_spot_rate(pair: str) -> float:',
    '    if pair in SPOT_RATES:',
    '        return SPOT_RATES[pair]',
    '    raise ValueError(f"Unsupported currency pair: {pair}")',
  ].join('\n');
  const ratesDiff = computeCodeProposalDiff(currentRates, proposals[1]);
  assert.doesNotMatch(ratesDiff, /-SPOT_RATES/);
  assert.match(ratesDiff, /\+    parts = pair\.split\("\/"\)/);
  assert.deepEqual(diffStatsOf(ratesDiff), { add: 5, del: 0 });
});

