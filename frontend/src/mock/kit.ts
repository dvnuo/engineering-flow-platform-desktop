// An assistant's instructions and skills in the stand-in: a folder of the
// member's own or an assistant type of the Portal, and the starter cards and
// the lists their fields pick from.

import type {
  AgentKitView, AssistantType, KitChoice, KitStatus, StarterAsk, StarterCard, StarterGroup, StarterItem, StarterList,
  StarterSource,
} from '../api';
import { none, query } from './core';
import { agents, portalSignedIn } from './index';

export const assistantTypes: AssistantType[] = [
  { id: 'type-developer', name: 'Developer', description: 'Code, reviews and pull requests', icon: 'code' },
  {
    id: 'type-analyst', name: 'Business analyst', icon: 'briefcase',
    description: 'Requirements, stories and roadmaps: turns interview notes and meeting transcripts into product requirements, '
      + 'breaks them down into user stories with acceptance criteria, and keeps the roadmap page on Confluence up to date with what Jira says.',
  },
];

// What a skill says it is for is written for the model, to pick it by, and can run long.
const pptxSkill = {
  name: 'pptx',
  description: 'Use this skill any time a .pptx file is involved in any way: as input, output, or both. This includes creating slide decks, '
    + 'pitch decks, or presentations; reading, parsing, or extracting text from any .pptx file; editing, modifying, or updating existing '
    + 'presentations; combining or splitting slide files; working with templates, layouts, speaker notes, or comments. Reply in the member’s language.',
};

// What the agents repository's portal/ folder gives a conversation to start with, shaped as Spark reads it.
const starterWelcome = '👋 I can work across Jira, Confluence, GitHub, and your repositories.\n\n'
  + 'Pick a starting point below, or just describe what you need. If I\'m missing\nsomething I need to do the job properly, I\'ll ask before I guess.';

const starterCards: StarterCard[] = [
  {
    title: 'Summarize a requirement', description: 'Turn an epic and its linked pages into a short, scoped brief.', icon: 'file-text',
    prompt: 'Summarize the requirement in {{input}}.\nInclude the scope, the acceptance criteria, and anything still ambiguous.',
    input: { label: 'Jira epic', placeholder: 'ABC-1000', source: 'jira.issues', params: { types: ['Epic'] } },
  },
  {
    title: 'Review a pull request', description: 'High-signal review feedback on an open pull request.', icon: 'git-pull-request',
    prompt: 'Review the pull request at {{input}}.\nFocus on correctness first, then on anything that will be hard to maintain.',
    input: { label: 'Pull request', placeholder: 'https://github.com/org/repo/pull/123', source: 'github.pull_requests' },
  },
  {
    title: 'Troubleshoot a service', description: 'Read-only root cause from the cluster, events, logs, and AWS evidence.', icon: 'stethoscope',
    prompt: 'Troubleshoot {{input}}.\nStay read-only.',
    input: { label: 'Service and environment', placeholder: 'payments-api in cps-dev' },
    fields: [
      { name: 'service', label: 'Service', type: 'text', placeholder: 'payments-api', required: true },
      { name: 'environment', label: 'Environment', type: 'text', placeholder: 'cps-dev', required: true, source: 'aws.accounts' },
      { name: 'symptom', label: 'What is wrong', type: 'textarea', placeholder: 'Pods restart every few minutes since this morning', required: false },
    ],
    template: 'Troubleshoot {{service}} in {{environment}}.\nWhat was reported: {{symptom}}\n'
      + 'Stay read-only: identify the account and cluster, check the running version, pod state,\n'
      + 'events, and logs for the failure window, then report the evidence and the most likely cause.',
  },
  {
    title: 'Search service logs', description: 'A bounded Splunk search summarized into first error, count, and signatures.', icon: 'scroll-text',
    prompt: 'Search the logs for {{input}}.', input: { label: 'Service and time window', placeholder: 'payments-api, last 2 hours' },
    fields: [
      { name: 'service', label: 'Service', type: 'text', placeholder: 'payments-api', required: true },
      {
        name: 'window', label: 'Time window', type: 'choice', placeholder: '', required: true, default: 'the last hour',
        options: ['the last hour', 'the last 2 hours', 'the last 24 hours', 'the last 7 days'].map((v) => ({ value: v, label: v })),
      },
      { name: 'look_for', label: 'What to look for', type: 'text', placeholder: 'errors, an exception, a request id', required: false },
    ],
    template: 'Search the logs for {{service}} over {{window}} with the search-service-logs skill.\nLook for: {{look_for}}\n'
      + 'Report the first error, the count, the top signatures, and the exact query used.',
  },
  {
    title: 'Run mobile scenarios', description: 'Pick the story and where to run it.', icon: 'smartphone', prompt: '',
    fields: [
      { name: 'story', label: 'Jira story', type: 'text', placeholder: 'FX-12', required: true, source: 'mobile.stories', params: { types: ['Story'] } },
      {
        name: 'platforms', label: 'Platforms', type: 'choice', placeholder: '', required: true, multiple: true, default: ['android', 'ios'],
        options: [{ value: 'android', label: 'Android' }, { value: 'ios', label: 'iOS' }],
      },
      { name: 'csv', label: 'CSV file', type: 'file', placeholder: '', required: false, accept: ['.csv'] },
    ],
    template: 'Run the mobile scenarios of {{story}} on {{platforms}}.',
  },
  {
    title: 'Open a pull request', description: 'Raise a PR from one of your recent branches.', icon: 'git-branch', prompt: '',
    fields: [
      { name: 'branch', label: 'Branch', type: 'text', placeholder: 'org/repo and branch', required: true, source: 'github.branches' },
      { name: 'base', label: 'Merge into', type: 'text', placeholder: "The repository's default branch", required: false },
    ],
    template: 'Open a pull request for {{branch}}.\nMerge it into {{base}}.',
  },
  {
    title: 'Explain unfamiliar code', description: 'How a file or subsystem actually works.', icon: 'search', prompt: '',
    fields: [
      { name: 'repo', label: 'Repository', type: 'text', placeholder: 'org/repo', required: true, source: 'github.repos' },
      { name: 'path', label: 'File or folder', type: 'text', placeholder: 'src/payments/client.py', required: true, source: 'github.paths', params: { repo: '{{repo}}' } },
    ],
    template: 'Explain how {{path}} in the repository {{repo}} works.',
  },
  {
    title: 'Ask the knowledge sources', description: 'Answer from the current Confluence, Jira, and repository sources on the knowledge map.', icon: 'book-open',
    prompt: '{{input}}\nAnswer from the knowledge sources listed in the instructions. Fetch them first and cite what you read.',
    input: { label: 'Your question', placeholder: 'How does a refund reach the ledger?', multiline: true },
  },
  {
    title: 'Draw a diagram', description: 'A Mermaid flow, sequence, or state diagram you can paste into a README or Confluence.', icon: 'workflow',
    prompt: 'Draw {{input}} as a Mermaid diagram.\nSay in one sentence what the diagram shows, and keep it to one screen.',
    input: { label: 'What to draw', placeholder: 'The release process', multiline: true },
  },
  {
    title: 'What changed this week', description: 'The commits and pull requests of the last seven days, in a few lines.', icon: 'git-branch',
    prompt: 'Tell me what changed in this project over the last seven days, from its commits and pull requests, in a few lines.',
  },
];

export function kitStatus(name: string): KitStatus {
  const choice = agents.find((a) => a.name === name)?.kit ?? none;
  const status: KitStatus = {
    agent: name, agents: false, instructions: [], skills: [], skipped: [], error: '', pending: false, welcome: '', cards: [],
  };
  if (choice.kind === 'folder') {
    Object.assign(status, {
      welcome: starterWelcome, cards: starterCards,
      agents: true, instructions: ['git.instructions.md', 'review.instructions.md'],
      skills: [
        { name: 'review-pull-request', description: 'Review a pull request and list what should change before it is merged' },
        { name: 'write-tests', description: 'Write unit tests for the code the member points at' },
        pptxSkill,
      ],
      skipped: ['old-notes: it does not start with front matter (a block between --- lines)'],
    });
  } else if (choice.typeId === 'type-analyst') {
    Object.assign(status, {
      agents: true,
      skills: [
        { name: 'write-product-requirements', description: 'Write a product requirements document from notes and interviews' },
        { name: 'break-down-user-stories', description: 'Break a requirement down into user stories with acceptance criteria' },
      ],
    });
  } else if (choice.kind === 'type') {
    Object.assign(status, {
      agents: true, instructions: ['git.instructions.md', 'review.instructions.md'],
      skills: [
        { name: 'review-pull-request', description: 'Review a pull request and list what should change before it is merged' },
        { name: 'write-tests', description: 'Write unit tests for the code the member points at' },
        pptxSkill,
      ],
    });
  }
  if (choice.kind && query.get('kit') === 'error') {
    status.error = choice.kind === 'folder'
      ? `open ${choice.folder}: The system cannot find the path specified.`
      : 'the EFP Portal cannot be reached: dial tcp: lookup portal.demo.example: no such host';
  }
  if (choice.kind && query.get('kit') === 'pending') status.pending = true;
  return status;
}

export const kitView = (name: string): AgentKitView => ({ choice: agents.find((a) => a.name === name)?.kit ?? none, status: kitStatus(name) });

export function checkKit(choice: KitChoice): KitChoice {
  if (choice.kind === 'folder') {
    if (!/^([A-Za-z]:[\\/]|\/)/.test(choice.folder ?? '')) throw `${choice.folder} is not a folder`;
    return { kind: 'folder', folder: choice.folder };
  }
  if (choice.kind === 'type') {
    const found = assistantTypes.find((x) => x.id === choice.typeId);
    if (!found || !portalSignedIn) throw 'the EFP Portal does not offer that assistant type. Sign in to the Portal to see the ones it has';
    return { kind: 'type', typeId: found.id, typeName: found.name };
  }
  return none;
}

// The lists a starter card's field picks from, as the stand-in Portal gives
// them (internal/demo/fakeportal/suggestions.go). ?lists=slow makes them slow,
// ?lists=fail makes them fail; Confluence is not set up.
export const mockSources: StarterSource[] = [
  { id: 'jira.issues', connector: 'jira', searchable: true },
  { id: 'mobile.stories', connector: 'jira', searchable: true },
  { id: 'github.pull_requests', connector: 'github', searchable: true },
  { id: 'github.branches', connector: 'github', searchable: true },
  { id: 'github.repos', connector: 'github', searchable: true },
  { id: 'github.paths', connector: 'github', searchable: true },
  { id: 'confluence.pages', connector: 'confluence', searchable: true },
  { id: 'ci.failed_builds', connector: 'jenkins', searchable: true },
  { id: 'aws.accounts', connector: 'aws', searchable: false },
];

export function mockList(source: string, ask: StarterAsk): StarterList {
  if (!portalSignedIn) throw 'sign in to the EFP Portal first';
  if (query.get('lists') === 'fail') return { source, state: 'unavailable', groups: [], connector: source.split('.')[0], reason: 'timeout', identity: '' };
  const ago = (hours: number) => new Date(Date.now() - hours * 3600000).toISOString().replace(/\.\d+Z$/, 'Z');
  const item = (value: string, title: string, subtitle = '', more: Partial<StarterItem> = {}): StarterItem => ({ value, title, subtitle, ...more });
  const words = ask.q.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const find = (items: StarterItem[]) => items.filter((i) => words.every((w) => `${i.value} ${i.title} ${i.subtitle}`.toLowerCase().includes(w)));
  const answer = (...groups: StarterGroup[]): StarterList => ({ source, state: 'ok', groups: groups.filter((g) => g.items.length), connector: source.split('.')[0], reason: '', identity: 'personal' });
  const listed = (groups: StarterGroup[]) => (ask.q.trim().length >= 2 ? answer({ id: 'results', items: find(groups.flatMap((g) => g.items)) }) : answer(...groups));
  switch (source) {
    case 'jira.issues':
    case 'mobile.stories':
      return listed([
        { id: 'viewed', items: [
          item('PAY-412', 'PAY-412', 'Payments API returns 502 after the 4.2 release', { meta: ago(2), badge: 'In Progress', fields: { key: 'PAY-412' } }),
          item('FX-12', 'FX-12', 'Pay a bill from the home screen', { meta: ago(30), badge: 'To Do', fields: { key: 'FX-12' } }),
        ] },
        { id: 'assigned', items: [item('WEB-77', 'WEB-77', 'The login page forgets the language', { meta: ago(72), badge: 'To Do', fields: { key: 'WEB-77' } })] },
      ]);
    case 'github.pull_requests':
      return listed([
        { id: 'review_requested', items: [
          item('https://github.example/example/payments/pull/7', 'Retry the card authorisation once', 'example/payments', { meta: ago(0.7), badge: '#7', status: 'open' }),
          item('https://github.example/example/web/pull/31', 'Keep the language on the login page', 'example/web', { meta: ago(5), badge: '#31', status: 'open' }),
        ] },
        { id: 'mine', items: [item('https://github.example/example/payments/pull/9', 'Log the gateway\'s answer on a 502', 'example/payments', { meta: ago(26), badge: '#9', status: 'draft' })] },
      ]);
    case 'github.branches':
      return listed([
        { id: 'no_pr', items: [item('branch feat/retry-timeout of example/payments (default branch main)', 'feat/retry-timeout', 'example/payments',
          { meta: ago(3), status: 'ahead', count: 2, fields: { repo: 'example/payments', branch: 'feat/retry-timeout', base: 'main' } })] },
        { id: 'has_pr', items: [item('branch fix/login-language of example/web (default branch develop)', 'fix/login-language', 'example/web',
          { meta: ago(5), badge: '#31', status: 'open', fields: { repo: 'example/web', branch: 'fix/login-language', base: 'develop' } })] },
      ]);
    case 'github.repos':
      return listed([{ id: 'recent', items: [
        item('example/payments', 'example/payments', 'The payments service', { meta: ago(3), fields: { repo: 'example/payments', base: 'main' } }),
        item('example/web', 'example/web', 'The member-facing web app', { meta: ago(5), fields: { repo: 'example/web', base: 'develop' } }),
      ] }]);
    case 'github.paths': {
      const trees: Record<string, StarterItem[]> = {
        'example/payments': [item('src/payments/client.py', 'src/payments/client.py'), item('src/payments/retry.py', 'src/payments/retry.py'), item('src/payments', 'src/payments', '', { status: 'folder' })],
        'example/web': [item('src/login/LoginPage.tsx', 'src/login/LoginPage.tsx'), item('src/i18n', 'src/i18n', '', { status: 'folder' })],
      };
      return answer({ id: 'all', items: find(trees[ask.params.repo?.[0] ?? ''] ?? []) });
    }
    case 'ci.failed_builds':
      return listed([
        { id: 'pr_checks', items: [item('https://github.example/example/payments/pull/7/checks', 'unit-tests on #7', 'example/payments', { meta: ago(0.6), status: 'failed', count: 3 })] },
        { id: 'jenkins', items: ask.recent.some((v) => v.startsWith('https://jenkins.example/job/'))
          ? [item('https://jenkins.example/job/payments-deploy/42/', 'payments-deploy #42', 'Jenkins', { meta: ago(2), status: 'failed' })] : [] },
      ]);
    case 'aws.accounts':
      return answer({ id: 'accounts', items: find([
        item('cps-dev', 'cps-dev', '111111111111 ap-east-1', { fields: { account: 'cps-dev', account_id: '111111111111', region: 'ap-east-1' } }),
        item('cps-prod', 'cps-prod', '222222222222 ap-east-1', { fields: { account: 'cps-prod', account_id: '222222222222', region: 'ap-east-1' } }),
      ]) });
    case 'confluence.pages':
      return { source, state: 'not_configured', groups: [], connector: 'confluence', reason: '', identity: '' };
  }
  throw 'this EFP Portal does not offer that to Spark yet (it answered 404)';
}
