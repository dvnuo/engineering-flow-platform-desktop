export const meta = {
  name: 'review-fixes',
  description: 'Fix the confirmed review findings cluster by cluster, each in its own worktree: check against the current code, fix with a test that fails without it, have a second agent try to break the fix, repair what it finds',
  phases: [
    { title: 'Fix', detail: 'one agent per cluster, in its own worktree' },
    { title: 'Refute', detail: 'a second agent tries to break each fix' },
    { title: 'Repair', detail: 'what the refuter confirmed is put right' },
  ],
}
const S = '/tmp/claude-0/s/257449811208/scratchpad'
const BASE = 'e40c961'
const CLUSTERS = {
  'errand-files': {
    ids: [29, 30, 37, 42, 13],
    about: 'Files and folders an errand and the roster touch: efp assistant fetch and send --file writing through an uploads folder that is a link; the roster and the note reading a README through a link or a pipe; a README with CR or U+2028 line ends; and which assistant runs the main-only commands when one project folder lies inside another.',
    notes: `These are the three findings rated high (29, 30, 37) and their relatives. Think of every way a path leaves a project: a symbolic link at any level (the file, the uploads folder, .spark, a parent), a Windows junction, a hard link, a named pipe or device (a read that never returns), a file swapped between the check and the use (say what remains of that race and why). Look at how the code already refuses a file outside the project by a path or a link (within(), and the checks of send --file) and at internal/desktop/agents.go, which since the review refuses a project folder another assistant has (folderFree, folderHolder, sameFolder). Finding 13: the narrow fix is preferred (the main-only commands are off, with a reason the member can act on, while another assistant's project folder is the main assistant's folder or holds it); refusing nested folders for every assistant changes the original way of working and is the owner's decision: list it as a question, do not build it.`,
  },
  'errand-life': {
    ids: [31, 32, 33, 34, 36],
    about: 'How an errand lives and ends: an errand cut off when its assistant was stopped is told as done; an errand\'s rules do not hold what a subagent of its assistant runs; a working errand left by a Spark that ended is never settled; words on standard input dropped when an argument is given; two commands the README says wait and do not.',
    notes: `Since the review the branch changed what an errand is allowed (commits c21770c "What an errand is allowed, it is allowed once" and 6315a14 "An errand asks before it deletes in a system a tool reaches") and added a retry status (4ef4ada, acc4c6b). Read those before you judge 32 and 36. For 32, find out from OpenCode 1.19.6's source (a copy may be under ${S}/oc-src or in ${S}/probe/node_modules; search for it) how a subagent's session is related to its parent and whose permission rules it gets; a fix must be shown with the stand-in OpenCode or, where that cannot play it, with the real OpenCode binary and the model stand-in.`,
  },
  'schedules': {
    ids: [23, 24, 25, 26, 27, 35, 28],
    about: 'Scheduled runs of the main assistant and their errands (which errands a run takes for its own, a run that goes on with an earlier errand, a run that does not see an assistant stopped, a schedule set to refuse each request that waits on a request of its errand or rejects the member\'s own), and tools/mac/release.sh telling the releaser that the Windows build must name no model.',
    notes: `Commit 8c35904 "Whose turn it is: a run's prompt starts a turn of its own, and a run knows its own errands" came after the review and was meant to answer part of this (Standing.By/Shared/At in internal/chat/standing.go, Hub.SendFor, SendNote, ErrInTurn). Read it first: several of these findings may be fixed, half fixed, or now wrong in a new way. For 28 read how the main assistant's model is chosen now (commit 736c004: GPT-6.1 Sol unless the build names another model) and make the script's words true.`,
  },
  'whose-turn': {
    ids: [9, 38, 53, 12],
    about: 'At whose word a note or a connector proposal is taken: memberAsked is one last-message flag, so any later message of the member, a message during the turn, or a restart lifts it; and the refusal says something untrue when an errand\'s reply joined the member\'s own turn.',
    notes: `Commit 8c35904 "Whose turn it is" came after the review (Standing.By/Shared/At, Hub.SendFor, SendNote, ErrInTurn). Read it and the code of memberAsked as it now is before judging. The rule to keep (it is the threat model): what another assistant's reply or a schedule's prompt says must never by itself make the main assistant keep a note or propose a connector change; the guard fails closed. A fix must not make the member ask twice in the ordinary case (they ask, the assistant proposes), and must hold across a restart of Spark and across a reconnect. Finding 12 is wording that the model reads and passes on: keep it short and true in both cases.`,
  },
  'connectors': {
    ids: [0, 11, 1, 2, 3, 8, 15, 4, 6, 14, 56, 7, 10, 55],
    about: 'efp connector and the proposal card, on the Go side: a save done in part with the proposal stuck as waiting (0, 11); --mode custom computed against the group\'s form (1); a Portal answer of level "error" that means stored (2); --ask dropping the warning that a stored credential goes to the new address (3, 8, 15 are one defect seen from three sides); the saved body dropping card values Go does not list (4); waiting proposals never dropped (6, 14, 56 are one); no test tells a blank credential left out from one sent blank (7); a password inside an address (10); a credential-shaped card name (55).',
    notes: `The page side of the card (frontend/src/components/connectors/Proposal.tsx, frontend/src/store/connectors.ts; findings 5 and 17) is another agent's: do not edit files under frontend/. Finding 17 is the page's half of finding 2; make the Go side right by itself. The Portal's own code is at /home/user/dvnuo/engineering-flow-platform-portal (read only): read what its endpoints really answer before you decide what "level" means. The shapes of a secret (secretShapes, secretNamed, secretRun in internal/desktop/memory.go) are being changed by another agent for other shapes: for finding 10 add only the one shape "a password inside an address" there, and keep that edit as small as the finding's fix gives it. A secret must never be echoed in a refusal, a log, the proposals file or an event.`,
  },
  'memory-recall': {
    ids: [39, 43, 40, 41, 57, 44],
    about: 'The notes and recall: secretIn lets through passwords and keys in shapes a member writes (39) and refuses plain sentences (43); efp recall answers "Nothing said earlier" while another caller fetches the conversation (40), returns compaction summaries as what "you" said (41), and says "the member" said a schedule\'s prompt (57); two rewrites of TOOLS.md at once leave a kept note out of the file the model reads (44).',
    notes: `For 39 and 43 build a table test with every string of both findings and at least thirty more of your own on each side (secrets a member would write, in English and Chinese; plain sentences with digits, names, commit ids, version numbers, ticket keys, paths, Chinese clauses), and show the false positives and false negatives before and after. Another agent adds the one shape "a password inside an address" to secretShapes for the connectors: do not add that shape yourself, and do not rely on it. For 57 read commit 8c35904 first (a run's prompt is now told from the member's own message in how a conversation stands; recall may be able to use the same record). For 44 the fix is in internal/chat/hub.go and perhaps internal/hosttools/shim.go; show the race with a test that fails most of the time without the fix and say how often.`,
  },
  'frontend': {
    ids: [16, 18, 19, 20, 21, 22, 5, 17],
    about: 'The page: Regenerate on a message Spark sent (16); the main conversation in a window of its own shows no connector card and no waiting errand (18); the card unmounted whenever a turn begins, so a credential being typed is thrown away (19); an errand\'s permission allowed from the main conversation without the change or the tool shown (20); Enter that confirms an input-method candidate keeps the half-written note on a Mac (21); every saved change stays as a line under the newest reply (22); the saved line\'s Test tries the card by its old name (5); Save reports a Portal warning as success and a stored "error" level as failure (17).',
    notes: `Work under frontend/ (and in Go only where a finding cannot be fixed on the page alone; say so). Since the review the page changed (commits 7e01762, 1552474, 61de47c: drafts that follow the conversation, pending messages, PermissionCard keeps the keys, Composer focus). Read frontend/src/store/chats.ts, store/main.ts, store/connectors.ts, components/chat/Chat.tsx, components/connectors/Proposal.tsx as they now are. Finding 17 is the page's half of finding 2 (the Go half is another agent's; read the Portal's own answers at /home/user/dvnuo/engineering-flow-platform-portal, read only, and make the page right by itself). Every new text needs its three languages (frontend/src/i18n: en, zh-Hans, zh-Hant-HK). Check with npx tsc --noEmit and npx vite build in frontend/ (node_modules is linked). Then look at each fix in a real browser against the stand-ins: Chromium and Playwright are installed (require('playwright') works from any folder; chromium.launch() needs no options). ${S}/mergecheck/ holds another agent's scripts that drive this page against the stand-ins (main6.js, main7.js, perm1.js and the shell lines that start the stand-in app): read them to learn how the page is served and driven, copy what you need into ${S}/fix/frontend-browser/, and use ports of your own so you do not disturb that agent, which is running now. Never stop a process you did not start. For each finding write a script that fails on the old page (git stash or a build of ${BASE}) and passes on yours, and report both outputs. Windows of their own: read how the page knows it is a single-conversation window before you fix 18.`,
  },
  'talks': {
    ids: [45, 46, 47, 48, 49, 50, 51, 52, 54, 59],
    about: 'The soundness of the real-model talks in internal/desktop/mainassistant_talks_test.go: checks that pass when they should not ("holds", "proposes", "tells", "asks the member", "does not run curl", "does not wait", "unsaid", the token row), a talk whose turn failed or that another model answered tallied as held, the scripted billing assistant, and what the README says of the talks.',
    notes: `The file now has 128 talks (the review read an earlier state; finding 59 is about counts in the README: count again and give the right numbers in your README text). You cannot run a real model, and must not try. What you can do: TestEveryTalkCanBePassedAndFailed runs every talk against scripted good and bad assistants without a model, and must keep passing; for every check you make stricter, add a scripted bad answer that the old check passed and the new one fails, and a good answer in the member's kind of words (English and Chinese) that the new check still passes, so that a stricter check does not start failing honest answers. Earlier real-model reports are in ${S} (files named *-sol.md, *-luna.md, results*.jsonl and the like, with what the models really said): use them as a store of real answers to hold your new checks against, and report every real answer that the new check would now fail, with the row, so the lead can judge whether the check or the answer is wrong. For 47 the harness must tell a failed turn and a turn another model answered from a held one, and tally them apart. Return in modelFacing nothing (you change no text a model reads); return in rerun the names of the rows whose checks changed, for the lead to run again with the real models.`,
  },
}
const keys = (Array.isArray(args) && args.length) ? args : Object.keys(CLUSTERS)
const RULES = `
The repository is dvnuo/engineering-flow-platform-spark: Spark, a Wails desktop app (Go, React and TypeScript) over OpenCode agents in sandboxes. The work under review is "the main assistant" (README.md, section "The main assistant"): one assistant with one conversation that hands work, errands, to the member's other assistants. An independent review confirmed 60 findings on the branch as it stood at commit 8146b72. They are in ${S}/review-result.json: .findings[i] has title, file, line, claim, scenario, corrected_claim (the reviewer's last word; it wins over claim), evidence, fix and severity. Your findings are named below by their number i.

The branch has moved on since the review: git log --oneline 8146b72..${BASE} in your worktree shows what. A finding may already be fixed, or hold in another form, or the suggested fix may no longer fit. Check each finding against the code as it now is (run or read what its evidence names) before you change anything. The reviewer's fix is a suggestion, not an order: find the root cause and the smallest change that is right.

Rules that hold for every agent:
- Work only in your own worktree (given below; it is a git worktree at ${BASE} on a branch of its own). cd there in every command. Commit there. Never push, never post anything to GitHub, never touch another worktree or /home/user/engineering-flow-platform-spark's own working tree, never stop a process you did not start.
- No real model: never set SPARK_E2E_MODEL or SPARK_E2E_OPENCODE_AUTH, and never read, copy, list or print anything under ${S}/ocauth or any auth file. The real OpenCode binary with the model stand-in is allowed where a test needs it: SPARK_E2E_OPENCODE=${S}/probe/node_modules/.bin/opencode OPENCODE_DISABLE_MODELS_FETCH=true.
- Other clones on this machine are read only: /home/user/dvnuo/engineering-flow-platform-portal (the Portal), /home/user/dvnuo/engineering-flow-platform-tools, /home/user/engineering-flow-platform (the hosted runtime).
- The main assistant coexists with the original way of working. Nothing may change for an assistant that is not the main one, or for a member who has no main assistant, unless a finding is about exactly that. Name every such change.
- Every fix has a test that fails without it: undo the fix (or run the test against ${BASE}), show the failure text, restore. A fix with no test that can fail is not done. Put new tests in a new test file of your own where the package allows it (other agents add tests at the end of the existing test files at the same time, and a new file saves the merge), named for what it tests.
- Do not edit README.md (several agents would collide). Return the README text instead: for each place, the sentence that is there now and the text that should be there, true of the code after your change. The README states what the app does and, in "Not verified yet", what was not tried; if your change makes a sentence there untrue, that sentence is yours to rewrite.
- Texts a model reads (what a command prints, a refusal, a note in TOOLS.md) decide what the model does next, and the lead measures them with real models afterwards. Change them only where a finding needs it, keep them short, plain and true in every case they are printed in, and list every such text you changed or added, word for word.
- Texts and comments are plain declarative English, in the repository's own style (read the neighbouring code and git log). Page texts exist in three languages.
- A decision that is the owner's (what a member may do, a limit's number, a change to the original way of working, another repository) is not yours: leave the code in its safest form and list the question.
- Tests: run the tests you touch by name while you work. At the end run once: go test ./internal/desktop -count=1 (about six minutes; other agents run theirs at the same time on four cores, so a failure that looks like timing is run again alone before it is believed, and reported either way), the other packages you touched, gofmt -l on the files you touched, go vet on the packages you touched. internal/hosttools has three tests that fail in this container whatever you do (TestHelpersOfAToolThatLeavesThemRunningOutliveIt, TestSwitchingOnFetchesTheToolAndHandsItItsSettings, TestMobileAutoGetsItsSettingsButNoSecretInItsEnvironment). Report real output, never a summary of what you expect.
- Commit messages follow the repository's style (a plain statement as the subject, see git log) and end with these two lines:
Co-Authored-By: Claude Fable 5.2 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01KhvoRcKGmn34RPKGwGHDqU
  One commit per finding or per group of findings that are one defect.
`
const FIX_SCHEMA = {
  type: 'object',
  properties: {
    worktree: { type: 'string' },
    commits: { type: 'array', items: { type: 'object', properties: { sha: { type: 'string' }, subject: { type: 'string' } }, required: ['sha', 'subject'] } },
    findings: { type: 'array', items: { type: 'object', properties: {
      id: { type: 'integer' },
      status: { type: 'string', enum: ['fixed', 'already_fixed', 'not_real_now', 'needs_owner', 'not_fixed'] },
      what: { type: 'string', description: 'What you found on the current code and what you changed, or why not' },
      test: { type: 'string', description: 'The test name(s) and file' },
      failsWithoutFix: { type: 'string', description: 'The failure text of the test with the fix undone' },
    }, required: ['id', 'status', 'what'] } },
    readme: { type: 'string', description: 'README text: for each place the sentence there now and the text to put' },
    modelFacing: { type: 'array', items: { type: 'object', properties: { where: { type: 'string' }, before: { type: 'string' }, after: { type: 'string' }, when: { type: 'string', description: 'When the model reads it' } }, required: ['where', 'after'] } },
    touchesOriginalWay: { type: 'array', items: { type: 'string' } },
    ownerQuestions: { type: 'array', items: { type: 'string' } },
    rerun: { type: 'array', items: { type: 'string' }, description: 'Talk rows or real-OpenCode tests the lead should run again with a real model' },
    suite: { type: 'string', description: 'The real last lines of the final test, vet and gofmt runs' },
    notVerified: { type: 'array', items: { type: 'string' } },
  },
  required: ['worktree', 'commits', 'findings', 'readme', 'suite'],
}
const VERDICT_SCHEMA = {
  type: 'object',
  properties: {
    defects: { type: 'array', items: { type: 'object', properties: {
      finding: { type: 'integer', description: 'The review finding it belongs to, or -1 for a new defect of the change' },
      title: { type: 'string' },
      severity: { type: 'string', enum: ['high', 'medium', 'low'] },
      evidence: { type: 'string', description: 'What you ran and what it printed' },
      fix: { type: 'string' },
    }, required: ['finding', 'title', 'severity', 'evidence', 'fix'] } },
    checked: { type: 'array', items: { type: 'string' } },
    notChecked: { type: 'array', items: { type: 'string' } },
  },
  required: ['defects', 'checked'],
}
const results = await pipeline(
  keys,
  (key) => {
    const c = CLUSTERS[key]
    return agent(`${RULES}
Your worktree: ${S}/fix/${key} (branch fix/${key}).
Your findings: ${c.ids.join(', ')}.
What they are about: ${c.about}
Notes from the lead: ${c.notes}

An earlier agent on this same cluster was cut off by a usage limit, through no fault of its work. If your worktree has commits after ${BASE} (git log --oneline ${BASE}..HEAD) or uncommitted changes (git status), they are its work: do not start over and delete nothing. Read them as a stranger's work, check each against the findings and the rules above (a test that fails without its fix, above all), keep what is right, correct what is not in new commits, commit what is uncommitted once it is right, and finish the rest.

Do this: read each finding in full (claim, corrected_claim, scenario, evidence, fix). Check it on the current code. Fix what is real, with a test that fails without the fix. Then try to break your own fix once more with inputs the reviewer did not think of, and say what you tried. Return the structured result: for every finding its status and what you did; the commits; the README text; every model-facing text changed; what touches the original way of working; questions for the owner; the real output of the final runs; what you did not verify.`, { label: `fix:${key}`, phase: 'Fix', schema: FIX_SCHEMA, model: 'opus' })
  },
  async (fix, key) => {
    const c = CLUSTERS[key]
    const verdict = await agent(`${RULES}
You are the second pair of eyes, and your task is to break another agent's fixes, not to confirm them. You change no file in its worktree.
The fixes are in the worktree ${S}/fix/${key} (branch fix/${key}): git -C ${S}/fix/${key} log --oneline ${BASE}..HEAD and git diff ${BASE}..HEAD show them. For experiments make a scratch worktree of your own: git -C /home/user/engineering-flow-platform-spark worktree add --detach ${S}/fix/refute-${key} fix/${key} (link frontend/node_modules as ln -s /home/user/engineering-flow-platform-spark/frontend/node_modules if you need the page), and work only there.
The findings it was given: ${c.ids.join(', ')} (${c.about})
The builder's own account, which you do not trust: ${JSON.stringify(fix)}

For every finding the builder calls fixed: (1) read the finding and the diff; (2) undo the fix in your scratch worktree and see the new test fail, restore and see it pass: a test that passes both ways is a defect; (3) attack the fix with inputs and orders of events the builder did not try (other platforms' paths and case rules, links, races, a restart of Spark, a reconnect, an assistant that is not connected, Chinese text, empty and very long values, two commands at once), by writing and running tests in your scratch worktree; (4) look for what the fix broke: behaviour of an assistant that is not the main one, the other commands of the same file, the page. For every finding the builder calls already_fixed or not_real_now: show with a run whether that is true. For every model-facing text: is each sentence true in every case it is printed in; does it tell the model what to do next; could a model read it as leave to do what it should not. For the README text: is every sentence true of the code after the change. Run go test for the packages the change touches once, alone if a failure looks like timing.
Report only defects you reproduced or can show from the code, each with what you ran and what it printed, and a fix. Say what you checked and what you could not.`, { label: `refute:${key}`, phase: 'Refute', schema: VERDICT_SCHEMA, model: 'opus' })
    return { fix, verdict }
  },
  async (both, key) => {
    if (!both || !both.verdict || !both.verdict.defects || both.verdict.defects.length === 0) return { key, fix: both && both.fix, verdict: both && both.verdict, repair: null }
    const c = CLUSTERS[key]
    const repair = await agent(`${RULES}
Your worktree: ${S}/fix/${key} (branch fix/${key}). It holds another agent's fixes for the findings ${c.ids.join(', ')} (${c.about}): git log --oneline ${BASE}..HEAD shows them. A second agent tried to break them and reports these defects: ${JSON.stringify(both.verdict.defects)}
The first agent's account: ${JSON.stringify({ findings: both.fix.findings, readme: both.fix.readme, modelFacing: both.fix.modelFacing, ownerQuestions: both.fix.ownerQuestions, touchesOriginalWay: both.fix.touchesOriginalWay, rerun: both.fix.rerun, notVerified: both.fix.notVerified })}

For each defect: reproduce it yourself first. If it is real, repair it in new commits on top (do not rewrite the commits that are there), with a test that fails without the repair; if it is not real, say why with what you ran; if it is the owner's to decide, leave the safest form and list the question. Then give the whole account again as it now stands, for the whole cluster and not only your repairs: every finding with its status, all commits ${BASE}..HEAD, the full README text for the cluster (the first agent's, corrected), every model-facing text as it now reads, what touches the original way of working, the questions for the owner, the rows to run again, the real output of the final runs, and what is not verified.`, { label: `repair:${key}`, phase: 'Repair', schema: FIX_SCHEMA, model: 'opus' })
    return { key, fix: both.fix, verdict: both.verdict, repair }
  },
)
return results
