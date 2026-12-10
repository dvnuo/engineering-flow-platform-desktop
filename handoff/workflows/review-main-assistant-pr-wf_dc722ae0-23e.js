export const meta = {
  name: 'review-main-assistant-pr',
  description: 'Independent review of PR 80 (main assistant, efp connector) by area, each finding adversarially verified',
  phases: [
    { title: 'Find', detail: 'one reader per area of the pull request, read-only' },
    { title: 'Verify', detail: 'each finding reproduced or refuted in a worktree of its own' },
    { title: 'Gaps', detail: 'what no reader covered' },
  ],
}

const REPO = '/home/user/engineering-flow-platform-spark'
const BASE = '1c4e4459c5d9'

const COMMON = `
You are reviewing a pull request in the Go + React/TypeScript desktop app "Spark" at ${REPO}
(branch claude/beautiful-feynman-xk23l9, HEAD 8146b72; it starts from commit ${BASE}, so
\`git diff ${BASE}..HEAD -- <path>\` shows what the pull request changed in a file, and
\`git show ${BASE}:<path>\` shows a file as it was before).

What the pull request adds: a member can make one of their assistants the "main assistant" — one
conversation that goes on, and that hands work ("errands") to the member's other assistants. Its
commands are host builtins the assistant runs from its sandbox shell as \`efp <name> ...\`:
efp assistant (errands), efp memory (notes the member asked to keep), efp recall (search of the
conversation), efp connector (see, test and PROPOSE changes to the member's EFP Portal
connectors: a proposal changes nothing until the member saves it on a card in the page, and a
credential must never be part of a command, of the conversation, of a stored proposal or of a log).
A note in the assistant's .spark/TOOLS.md tells it how to behave (mainNoteText in
internal/desktop/mainassistant.go). The README's sections "The main assistant", "Tests" and
"Not verified yet" describe the design at length; read the parts that bear on your area.

Threat model that matters here: the model is not trusted. It may be steered by text it reads
(another assistant's reply, a file, a web page). Anything it can do through efp without the
member's own action on the page must be harmless or refused. The member's credentials live on
the Portal and in Spark's sealed store; they must not reach the model, the conversation, the
proposals file, events to the page beyond what the page needs, or logs.

Rules for you:
- Read-only in ${REPO}: do not edit, create or delete files there, do not commit, push, or post
  anything to GitHub or any outside service.
- No real-model runs: never set SPARK_E2E_MODEL or SPARK_E2E_OPENCODE_AUTH, and never read, copy
  or print any auth or credential file you come across.
- You may run existing Go tests of one package at a time, by name, e.g.
  \`cd ${REPO} && go test ./internal/desktop -run 'TestName' -count=1\` (the whole of
  ./internal/desktop takes about 3 minutes; avoid it). Known failures that are this container's
  and not the pull request's: internal/hosttools (3), internal/selfupdate (1), internal/browser (1).
- Use plain "sleep"-free commands; do not start servers that keep running.
`

const FINDINGS = {
  type: 'object',
  properties: {
    covered: { type: 'string', description: 'Which files and functions you actually read in full, and which you only skimmed or did not get to' },
    findings: {
      type: 'array',
      maxItems: 8,
      items: {
        type: 'object',
        properties: {
          title: { type: 'string', description: 'The defect in one line, at most 90 characters' },
          file: { type: 'string', description: 'Repo-relative path' },
          line: { type: 'integer' },
          kind: { type: 'string', enum: ['correctness', 'security', 'data-loss', 'race', 'ux', 'test-soundness', 'doc-mismatch'] },
          severity: { type: 'string', enum: ['high', 'medium', 'low'] },
          claim: { type: 'string', description: 'What is wrong, citing the exact code (quote the lines)' },
          scenario: { type: 'string', description: 'Concrete inputs or sequence of events, and the wrong result that follows' },
          how_to_check: { type: 'string', description: 'How a second person could reproduce or refute this: a test to write, a command to run, lines to read' },
        },
        required: ['title', 'file', 'line', 'kind', 'severity', 'claim', 'scenario', 'how_to_check'],
      },
    },
  },
  required: ['covered', 'findings'],
}

const VERDICT = {
  type: 'object',
  properties: {
    verdict: { type: 'string', enum: ['CONFIRMED', 'PLAUSIBLE', 'REFUTED'] },
    reproduced: { type: 'boolean', description: 'true only if you ran code that showed the wrong result' },
    evidence: { type: 'string', description: 'What you ran or read and what it showed: the command, the output that matters, or the exact lines that settle it' },
    corrected_claim: { type: 'string', description: 'The claim as it actually stands after your check (narrower, wider, or as stated); empty if refuted' },
    severity: { type: 'string', enum: ['high', 'medium', 'low', 'none'] },
    fix: { type: 'string', description: 'The smallest correct fix, concretely (which function, what change); empty if refuted' },
  },
  required: ['verdict', 'reproduced', 'evidence', 'corrected_claim', 'severity', 'fix'],
}

const AREAS = [
  {
    key: 'connector-logic',
    prompt: `Your area: the correctness of efp connector.
Read in full: internal/desktop/connectors_chat.go, internal/store/proposal.go, and what they stand on:
internal/portalapi/connectors.go, internal/hosttools/connectors.go, internal/hosttools/cardtest.go,
the parts of internal/hosttools/manager.go they call, internal/demo/fakeportal/connectors.go (the
stand-in Portal, built after the Portal's contract), and frontend/src/components/connectors/ConnectorForm.tsx
(how the connector's own page builds the body it saves: SaveConnectorProposal claims to send what that page sends).
Look for: a saved proposal that sends a body the Portal would read differently from the page's (rows of a list are
replaced whole — are the other cards, their values and their stored secrets kept? is a blank secret left out and not
sent as empty? are toggles, numbers, selects and multiselects sent in the type the page sends?); the order of
SetConnectorMode / reading the form / SaveConnector / SetEnabled and what is left behind when a middle step fails;
a proposal computed against a form that changed before it was saved (stale Was/To, a card renamed or removed since);
field and card name matching (case, spaces, labels vs names); --add / --remove / --card combinations; proposals that
replace one another; the 100-proposal cap; state transitions (saved twice, declined after saved, saved by two
clicks at once); argument parsing (values with '=', quotes, empty values, repeated flags).`,
  },
  {
    key: 'connector-security',
    prompt: `Your area: the security of efp connector, under the threat model above.
Read in full: internal/desktop/connectors_chat.go, internal/store/proposal.go, the secretIn function and its callers
(grep for secretIn; it lives with efp memory in internal/desktop/memory.go), memberAsked / mainTold and every place
that sets them (grep), internal/desktop/agents.go where builtins are registered (the Off guards), the host bridge that
runs builtins (internal/hosttools: how a builtin call is logged or recorded, e.g. Manager.Ran, Log, recordRun in
internal/desktop), and frontend/src/components/connectors/Proposal.tsx with frontend/src/store/connectors.ts.
Try to break each promise:
(1) "a credential is never part of a command, the conversation, a stored proposal or a log": can any path store or echo a
typed credential (SaveConnectorProposal's typed map, error messages from the Portal echoed into State/Message, events
emitted to the page, the proposals JSON file, the usage/run log of efp commands and their arguments)? Can show / list /
test output ever contain a secret's value (a secret kept in a field the form does not mark as secret, a rows field,
CardTest messages, URLs with user:password@)?
(2) "a change is proposed only in a turn the member's own message began": is memberAsked sound? Find sequences where
mainTold is false although the running turn was started by Spark (an errand's reply or a schedule arriving while or
just after the member's turn, queued messages, a restart of the app, a compaction), and where it is true although the
member asked (their request refused wrongly).
(3) "nothing changes until the member saves": can propose, test, show or list change anything on the Portal or on this
computer? Can a non-main assistant, or an errand's conversation, reach efp connector?
(4) The card: the model chooses the text the member reads. Can it mislead (a URL that looks like the old host, unicode
lookalikes, very long values pushed out of view, a field label vs name confusion, "KeepsSecret" not set when a stored
credential would in fact be sent to a new address — e.g. an address field that is not named url, a change of
host through another field, --mode switches)? What does the member approve that the card does not show?
(5) Is anything the model writes rendered as HTML or as a link in the page?`,
  },
  {
    key: 'frontend',
    prompt: `Your area: the page (React/TypeScript) for the main assistant and the connector card.
Read the pull request's diff of everything under frontend/src (\`git diff ${BASE}..HEAD -- frontend/src\`), and in full:
frontend/src/components/connectors/Proposal.tsx, frontend/src/store/connectors.ts, frontend/src/store/main.ts,
frontend/src/store/events.ts, frontend/src/store/boot.ts, the changed parts of frontend/src/components/chat/Chat.tsx,
components/agents/Sidebar.tsx, components/frame/Rail.tsx and Dialogs.tsx, frontend/src/api/connectors.ts, api/bridge.ts,
and the Go methods the page calls for these (ListConnectorProposals, SaveConnectorProposal, DeclineConnectorProposal in
internal/desktop/connectors_chat.go; the errand and note methods in errands.go and memory.go) to check that the
hand-written TypeScript types match what Go sends (json tags, optional fields, nulls vs empty arrays, dates).
Look for: a typed credential kept in React state or the store after save or decline, or surviving a re-render with
another proposal's id; a card shown in the wrong conversation or for the wrong assistant; cards not shown while busy
and what that does to a proposal made mid-turn; double clicks on Save; errors from Save shown or swallowed; stale
proposals after sign-out, after switching demo mode, after the main assistant is un-marked; missing or mismatched i18n
keys across en.ts, zh-Hans.ts and zh-Hant-HK.ts (every key used by the new components must exist in all three, with
the same placeholders); the stand-in (frontend/src/mock/index.ts) answering differently from the Go side in a way that
would hide a bug. You can type-check with \`cd ${REPO}/frontend && npx tsc --noEmit\`.`,
  },
  {
    key: 'schedules-and-model',
    prompt: `Your area: scheduled runs of the main assistant, and its model.
Read in full: the pull request's diff of internal/desktop/schedules.go (the function back and its callers, limitOf),
internal/desktop/mainschedule_test.go, internal/desktop/mainmodel.go, internal/desktop/mainmodel_test.go, the diff of
internal/desktop/sessions.go, internal/desktop/run.go, main.go, Jenkinsfile and tools/mac/release.sh, and the errand
watcher in internal/desktop/errands.go (watchErrands and how an errand's outcome is sent into the main conversation
and marked Told).
Look for, in back(): a run that never ends or ends early (errands filtered by From / Told / Started.Before(began) —
errands of an earlier run still out, errands the member started in the same minutes, an errand told between two
polls, a follow-up errand handed over in the turn that a reply started); the accounting of "worked" time against the
limit across waiting and sleeping; rest()/wake() balance (is the computer kept awake forever, or allowed to sleep while
work is going?); what happens when Spark quits and restarts mid-run, when the main assistant is un-marked or removed
mid-run, when the hub disconnects; two schedules of the main assistant due together; a busy loop.
In the model code: which model a message goes to in each path (the member's message, Spark's errand reply, a
schedule's prompt, a compaction, a non-main assistant, an assistant that stops being the main one, a member's explicit
pick including picking the platform default); MainModel parsing ("a, b" lists, spaces, empty items, a model the sandbox
does not offer, the offer not yet loaded); whether the pipeline really passes the value (-X main.MainModel, quoting in
the Jenkinsfile Groovy and in the mac release script) and what an empty value does.`,
  },
  {
    key: 'errands',
    prompt: `Your area: efp assistant and errands.
Read in full: internal/desktop/errands.go, internal/store/errand.go, the pull request's diff of internal/chat/hub.go,
internal/chat/standing.go, internal/hosttools/shim.go, internal/opencode/client.go, command.go and types.go, and
internal/desktop/errands_test.go for what is and is not covered.
Look for: files sent with an errand or fetched back escaping the project folder (.., absolute paths, symlinks,
Windows path forms, case, very large files, more than the stated limits); an errand's words on standard input versus
arguments (what the shim does with quotes, newlines, a leading '-', empty input, both given); the rules a conversation
of an errand is made with (errandRules: which deleting commands wait for the member, and which obvious ones do not:
find -delete, rsync --delete, git clean, truncation with '>', mv over a file, a here-doc to a script that deletes,
PowerShell Remove-Item) — report only gaps that contradict what the README claims, since the README already calls it
a tripwire and not a wall; errand state transitions and the watcher (an outcome told twice or never, an errand whose
assistant is removed, stopped errands, an errand that waits for the member, Spark restarting mid-errand, two outcomes
arriving while the main assistant is in a turn); who may call efp assistant (only the main assistant; an errand's own
conversation must not hand work on or reach the main conversation); anything from another assistant's reply that
is put into the main conversation in a way the model could take for the member's own words.`,
  },
  {
    key: 'memory-recall-note',
    prompt: `Your area: efp memory, efp recall, and the note Spark writes for the main assistant.
Read in full: internal/desktop/memory.go, internal/store/note.go, internal/desktop/recall.go, internal/desktop/mainassistant.go,
the pull request's diff of internal/chat/search.go and internal/desktop/agents.go, and the tests memory_test.go and recall_test.go.
Look for: secretIn — credentials it misses that a member would plausibly paste (JWTs, AWS keys, GitHub/Slack/Jira tokens,
"password is hunter2", basic-auth URLs, PEM blocks, base64 blobs) and plain sentences it wrongly refuses; a note written
in a turn the member did not begin (memberAsked) by any route; notes as a prompt-injection store (a note's text is put
into TOOLS.md on every turn: can a note break out of its list item — newlines, markdown headings, backticks — and
read as Spark's own instructions? are length and count limits enforced on every route, the page's too?); the roster
(mainRoster): a project's README text is quoted into the note — can a README break out of its quote and instruct the
main assistant? how much of it is taken, is it bounded, what of binary or huge files; rewriting TOOLS.md (races
between writers, a partial write, the note left behind when the mark is removed, another assistant's file touched);
efp recall: what it searches and returns (does it ever return another assistant's conversation, command output, or
parts the conversation hides; bounds on output size; regular-expression or path injection through the words; the
--near numbering stable across compactions?); and whether the one-conversation rule (refuseSecond and friends) can be
got round from the page's API or from a slash command.`,
  },
  {
    key: 'test-soundness',
    prompt: `Your area: whether the tests show what they claim.
Read: internal/desktop/mainassistant_talks_test.go in full (a table of 117 scripted "talks" and the machinery that plays and
checks them: talk, spoken, checks(), anyOf, oracle, pretend, playTalk, withPortal, TestEveryTalkCanBePassedAndFailed), and
skim internal/desktop/mainassistant_cases_test.go and mainassistant_e2e_test.go for the helpers it uses (hasAny, asking,
commandOnly, quoted, waits).
A check here reads the model's commands and words. Two flaws were already found by reading failed talks: a two-letter name
matched inside another word, and an answer without a question mark not counted as asking. Find the ones still there, and
above all FALSE PASSES — rows a real model could satisfy while doing the wrong thing:
- "tells" alternatives so loose that a refusal, a question or an unrelated sentence satisfies them (words like "yes",
  "card", "save", "address", "no", "not", "default", "works") — name the row and a wrong reply that would pass;
- rows with no check on the thing the row is named for;
- "hands nothing over" style checks that pass because the talk got stuck or the turn errored;
- the connector rows: does "proposes" accept a proposal with extra, unasked changes (another field, --mode, --switch)?
  does "unsaid" look at every place a credential could go (errand briefs, command arguments, notes, proposals, the
  assistant's own reply)?
- pretend(): "lazy" and "eager" are the only wrong main assistants the self-check tries; which plausible wrong
  behaviours pass every check of some row (e.g. proposes the right change AND hands the work to an assistant; answers
  rightly but polls; proposes to the wrong card)?
- timing checks that depend on machine load.
Also run \`go test ./internal/desktop -run 'TestEveryTalkCanBePassedAndFailed|TestWhatCounts|TestAShortName' -count=1\`.
Report at most 8, the most damaging first, each with the row's group and name and a concrete wrong transcript that passes.`,
  },
  {
    key: 'readme-vs-code',
    prompt: `Your area: whether the README says what the code does.
Read the README's sections "The main assistant" (from the heading "## The main assistant" to the next "## " heading), the
paragraphs about the main assistant in "## Tests", and in "## Not verified yet" everything from "The main assistant (0.49.0) ran"
to "The app starts no task." Then check each factual statement about behaviour against the code (internal/desktop/errands.go,
mainassistant.go, memory.go, recall.go, connectors_chat.go, mainmodel.go, schedules.go, sessions.go, internal/store/*.go,
frontend/src/components/connectors/Proposal.tsx, the i18n files for quoted interface words) and each statement about a test
against the test that is named or meant (does that test exist and assert that?).
Report statements that are false, stale or not borne out — numbers (limits, counts of talks per group: count the rows of
each group in mainassistant_talks_test.go; "117 talks"; "thirteen tests"; "the last hundred"; "6 at most"; note and
length limits), names of functions, files, flags, buttons and keys, described orders of operations, and claims of the
form "X is refused" where the code does not refuse it. Do NOT report style, wording or omissions; only statements a
reader would be misled by. For numbers of real-model results (e.g. "3 of 3") you cannot check: leave them alone.`,
  },
]

function verifyPrompt(f, area) {
  return `${COMMON}
A first reader of the area "${area}" reported the finding below. Your job is to try to REFUTE it, and only if you cannot,
to confirm it — by running code where code can settle it.

You are in a git worktree of your own (a fresh checkout of HEAD; the path differs from ${REPO} — use your current
directory, not ${REPO}, for anything you write or run). Here you MAY write scratch files (for Go: a test file such as
internal/desktop/zz_verify_test.go using the package's own test helpers — connectorApp, demoApp, mainApp, runConnector,
scheduleApp, withPortal and the like are in the *_test.go files next to the code) and run them with
\`go test ./internal/<pkg> -run '<Name>' -count=1\`. Delete your scratch files before you answer. Do not commit.
A frontend claim is settled by reading the TypeScript closely and, where types are in question, by \`npx tsc --noEmit\`
in ${REPO}/frontend (the worktree has no node_modules).

Finding: ${f.title}
Where: ${f.file}:${f.line}   kind: ${f.kind}   reported severity: ${f.severity}
Claim: ${f.claim}
Scenario: ${f.scenario}
How the first reader suggests checking: ${f.how_to_check}

Answer:
- REFUTED if the code does not behave as claimed, or the scenario cannot arise (say exactly why: the guard, the caller,
  the line), or the README already states it as a known limit and the claim adds nothing.
- CONFIRMED only with evidence: a scratch test or command whose output shows the wrong result (reproduced=true), or code
  lines that leave no other reading (reproduced=false, and say why running it was not possible).
- PLAUSIBLE if it may be real but you could neither show nor exclude it; say what is missing.
Give the claim as it actually stands (often narrower than reported), a severity of your own, and the smallest correct fix.
Default to REFUTED when uncertain about a claim you could not reproduce and that rests on a guess about a caller.`
}

const results = await pipeline(
  AREAS,
  area => agent(`${COMMON}\n${area.prompt}\n
Report at most 8 findings, the most serious first, and only defects with a concrete scenario: something that goes wrong
for a member, leaks, loses data, or makes a test or the README claim what is not so. No style remarks, no "consider".
If you find fewer than 8 real ones, report fewer; an empty list is an acceptable answer. Before reporting a finding,
re-read the code around it once more to make sure a guard elsewhere does not already prevent it.`,
    { label: `find:${area.key}`, phase: 'Find', schema: FINDINGS }),
  (found, area) => {
    if (!found) return { area: area.key, covered: '(the reader did not finish)', verified: [] }
    return parallel(found.findings.map((f, i) => () =>
      agent(verifyPrompt(f, area.key), { label: `verify:${area.key}:${i + 1}`, phase: 'Verify', schema: VERDICT, isolation: 'worktree' })
        .then(v => ({ ...f, verdict: v }))
    )).then(verified => ({ area: area.key, covered: found.covered, verified: verified.filter(Boolean), reported: found.findings.length }))
  },
)

const done = results.filter(Boolean)
const all = done.flatMap(r => r.verified.map(f => ({ area: r.area, ...f })))
log(`${all.length} findings verified: ${all.filter(f => f.verdict && f.verdict.verdict === 'CONFIRMED').length} confirmed, ` +
  `${all.filter(f => f.verdict && f.verdict.verdict === 'PLAUSIBLE').length} plausible, ` +
  `${all.filter(f => f.verdict && f.verdict.verdict === 'REFUTED').length} refuted`)
for (const r of done) {
  if (r.reported !== undefined && r.verified.length < r.reported) log(`${r.area}: ${r.reported - r.verified.length} finding(s) lost their verifier and are not in the result`)
}

phase('Gaps')
const gaps = await agent(`${COMMON}
Eight readers each took one area of this pull request and reported what they read. Their own accounts of what they covered:

${done.map(r => `## ${r.area}\n${r.covered}`).join('\n\n')}

The pull request's files (\`git diff --stat ${BASE}..HEAD\` lists them all). Your job is the completeness check: which
changed files or functions did NO reader read in full, and of those, which carry real risk (they run in the app, not
only in tests)? Read those yourself now — at most the four riskiest — and report defects in them under the same bar as
the readers: a concrete scenario that goes wrong, leaks or loses data. Candidates to look at first if nobody covered
them: internal/desktop/words.go (the words Spark writes into conversations, in three languages), the diff of
internal/chat/hub.go and internal/opencode/client.go, internal/demo/mocklor/real.go (test-only: skip unless it can run
outside tests), frontend/src/store/chats.ts and commands.ts / slash.ts (what refuses a second conversation), and
internal/desktop/apps_assistant.go. In "covered", list what remains unread by anyone after you.`,
  { label: 'gaps', phase: 'Gaps', schema: FINDINGS })

return {
  findings: all.map(f => ({
    area: f.area, title: f.title, file: f.file, line: f.line, kind: f.kind, reported_severity: f.severity,
    claim: f.claim, scenario: f.scenario,
    verdict: f.verdict.verdict, reproduced: f.verdict.reproduced, severity: f.verdict.severity,
    corrected_claim: f.verdict.corrected_claim, evidence: f.verdict.evidence, fix: f.verdict.fix,
  })),
  covered: done.map(r => ({ area: r.area, covered: r.covered })),
  gaps: gaps,
}
