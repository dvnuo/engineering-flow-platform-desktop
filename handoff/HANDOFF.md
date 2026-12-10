# 主助理（PR #80）交接说明：从云端会话转到本地

写于 2026-12-10。云端会话停在这里；本地会话从这份说明接着做。

> **更新（2026-12-10 12:45 UTC）：PR #80 已经 squash 合进 master（01149c1）。** 合并前分支上还有一个 f2567e6，master 也合进了 #90（图片测试的偶发失败已修）。所以下面凡是说"合进 PR #80 分支"的地方，都改为：
>
> - 从最新的 master 新建一条 `claude/…` 分支（例如 `claude/main-assistant-review-fixes`），之后开一个新的草稿 PR。
> - **不要 merge `claude/review-fix-*`**：它们带着 PR #80 压缩前的历史（基于 e40c961），merge 会把整个旧历史再放一遍。改为每组 `git cherry-pick e40c961..origin/claude/review-fix-<组>`，冲突按组解决。`claude/preset-spark-kit` 同理，`git cherry-pick 61de47c..origin/claude/preset-spark-kit`。
> - connectors 一组已经由本地会话做完，并随 #80 进了 master（aea28a5），不用再取。
> - 在 master 01149c1 上模拟（`git merge-tree --merge-base=<基点> origin/master <分支>`）的结果：
>   - 能干净放上去：errand-files、errand-life、schedules、whose-turn、preset-spark-kit。
>   - 会冲突：frontend（`frontend/src/store/index.ts`、`internal/desktop/connectors_chat.go`，后者就是与 connectors 重复的"一次只保存一个"，以 master 上的为准）；memory-recall（`internal/desktop/memory.go`、`internal/opencode/types.go`）；talks（`internal/desktop/mainassistant_talks_test.go`）。
> - 版本号按 master 当时的下一个版本走（master 现在是 0.57.0）。
> - "重写 PR #80 的正文"改为：新 PR 的正文写清这一轮的修复；PR #80 已合并，它的正文是否还要补，问用户。

## 0. 先取下来（在本地仓库里）

所有分支都已推到 GitHub：

- Spark（engineering-flow-platform-spark）：`claude/beautiful-feynman-xk23l9`（PR #80，@ 24436fb）、8 条 `claude/review-fix-*`、`claude/preset-spark-kit`；本说明和结果文件在 `claude/handoff-notes` 的 `handoff/` 下。
- agents（engineering-flow-platform-agents）：`claude/preset-on-demand`。

```bash
# Spark
git fetch origin
git checkout claude/beautiful-feynman-xk23l9 && git pull
git branch -a --list '*claude/review-fix-*' '*claude/preset-spark-kit' '*claude/handoff-notes'
git worktree add ../spark-handoff-notes origin/claude/handoff-notes   # 读 handoff/HANDOFF.md 和 results/

# agents
git fetch origin && git checkout claude/preset-on-demand
```

`claude/review-fix-memory-recall` 推送前改写过一个提交：GitHub 的密钥扫描把 `secrets_test.go` 里三条编造的测试字符串（Stripe、Slack token、Slack webhook 的样子）当成了密钥，这三条改成了运行时拼接。所以那条分支上 16432f9 → adb6e5f、dedb002 → 9b58540，`results/` 里提到的还是旧编号。测试字符串以后也要这样写，否则推不上去。

交接包里的两个 bundle 内容与 GitHub 上的相同（memory-recall 除外，它是改写前的），只作备份。

## 1. 现在的状态

### PR #80（已推送，`claude/beautiful-feynman-xk23l9` @ 24436fb，0.57.0，可合并）

- 已合并 master 到 0.56.0（#87 Copilot 图片、#88 折叠会话列表、#89 新助理放在工作区文件夹），本分支版本 0.57.0。
- 页面：同字消息的匹配、发送失败后"待定到本轮结束"（b04d9e0）、两条斜杠命令回声倒序（24436fb，**还没有用浏览器验证**）。
- Go 套件在合并后通过：desktop 375 s、chat、lorica、version；vet（含 Windows）通过；tsc、vite build 通过。
- 已知的、与本 PR 无关的失败：`internal/hosttools` 3 个、`internal/selfupdate` 1 个、`internal/browser` 1 个（云容器自身的）；master 的 `TestGitHubCopilotIsNeverSentAPicture` 在机器忙时偶发失败（在 master 上 20 次失败 2 次）；`gofmt -l` 列出的 3 个文件与 master 相同。

### 8 组审查修复（都基于 e40c961，**都没合进 PR #80**）

流程是"修复 → 另一个代理试着推翻 → 返修"。停下时：

| 分支 | 修复 | 推翻 | 返修 | 备注 |
|---|---|---|---|---|
| `claude/review-fix-connectors` | ✅ 10 提交 | ✅ 找出 7 处 | 部分：cff90a7、3395a8b、d0c45b5 + **WIP 58565e3** | 推翻结果见 `results/fixes-b--refute-connectors.json`；还缺："Left empty…" 一句在有两个凭证时不对、卡片名拒绝的措辞、show 头部没遮密码、部分保存后丢了卡片名（WIP 里有测试） |
| `claude/review-fix-talks` | ✅ 8 提交 | ✅ | ❌ | 推翻结果见 `results/fixes-b--refute-talks.json` |
| `claude/review-fix-memory-recall` | ✅ 7 提交 | ❌（停时在跑） | ❌ | |
| `claude/review-fix-frontend` | ✅ 10 提交 | ❌ | ❌ | 与 connectors 都做了"一次只保存一个提议"（30100669 vs d0c45b5），合并时二选一 |
| `claude/review-fix-errand-files` | ✅ 4 提交 | ❌ | ❌ | |
| `claude/review-fix-whose-turn` | ✅ 4 提交 | ❌ | ❌ | 改了给模型看的拒绝文字，要用真实模型重跑 |
| `claude/review-fix-errand-life` | ✅ 11 提交 | ❌ | ❌ | 差事禁用 subagent、更多删除命令要先问 |
| `claude/review-fix-schedules` | 部分：3 提交 + **WIP 6c2150d** | ❌ | ❌ | 修复本身没做完 |

每组的详细结果在 `handoff/results/fixes-*--fix-<组>.json`，字段：`findings`（每项 fixed/refuted、测试、去掉修复时失败的输出）、`readme`（代理没有直接改 README，而是给出要替换的文字）、`modelFacing`（给模型看的文字改了什么）、`rerun`（要用真实模型重跑的用例）、`ownerQuestions`、`notVerified`。原始审查的发现在 `results/review--*.json`，各组的任务说明在 `workflows/review-fixes-wf_a4421a60-93b.js`。

WIP 提交（标题以 "WIP, unfinished and not tested" 开头）是代理被停下时手上的改动，原样保存，先审再用。部分提交的署名行写的是 Fable 5.2，实际由 Opus 5.5 完成；合并时可以顺手改正。

### 预设拆分（task #20）

- agents 仓库 `claude/preset-on-demand`（基于 master 47ea3dd）：be3fe5a 搬移、b4c030e 常驻小部分 + 按需指南、2d29864 改正四处过时说法、35c33ce、cfbfb58（按核查结果补常驻规则的漏洞）、**WIP a57d721**（check_branch.py）。
- 核查结果（`results/preset--verify-*.json`）：搬移逐字节一致；常驻部分 72,482 → 17,896 字节；Portal 复制和运行时加载正常。`verify-harm` 指出常驻文字比原来放宽：
  - 成员要求时可以重跑部署任务；
  - "不读 Kubernetes Secret"只在排查时成立；
  - 没有排除 `kubectl exec/port-forward/cp`；
  - "拒绝即最终"与运行时的回退冲突。

  cfbfb58 是针对这些的修复，**需要逐条核对是否都改到了**，且总量仍在 18,000 字节以内。`verify-moves` 还指出 check_branch.py 有几种方式会被绕过、清单里少 8 句 "before you"。
- Spark 侧 `claude/preset-spark-kit`（基于 61de47c，2 提交 + **WIP 5351408**）：kit 把 `instructions/skills/<name>/SKILL.md` 当作 skill。已知问题：
  - 叠到当前 PR 分支后，`TestAGuideIsASkillOfTheServer` 因为写死的标记值失败；
  - DESKTOP.md 新加的几句在某些情况下不成立；
  - README 的 kit 一节没有提到指南和 `hosted_only`；
  - 真实 OpenCode 测试里模型还会看到容器自己的 skill（要设 `OPENCODE_DISABLE_EXTERNAL_SKILLS`）。

  见 `results/preset--verify-spark-kit.json`、`results/preset--build-spark-kit.json`（`readme_text_for_spark`）。

## 2. 待办清单（按顺序）

1. **导入**（第 0 节）；确认 PR #80 分支在 24436fb，跑一遍 `go build ./... && go vet ./internal/...`、`cd frontend && npx tsc --noEmit && npx vite build`。
2. **补完审查修复的流程**，每组在自己的 worktree 里做：
   - schedules：做完修复（从 WIP 6c2150d 继续）。
   - connectors：做完返修（从 WIP 58565e3 继续，对照 refute 的 7 条）。
   - talks：按 refute 结果返修。
   - memory-recall、frontend、errand-files、whose-turn、errand-life、schedules：各让一个独立的代理试着推翻修复（写会失败的测试），确认的问题再返修。
   - 每个修复都要有"去掉修复就失败"的测试。
3. **合进 PR #80 分支**，一组一组 merge，预计冲突：
   - `internal/desktop/mainassistant_talks_test.go` 与 README：PR 分支在 e40c961 之后加了 36e751d 和合并。
   - `frontend/src/store/chats.ts`、`Chat.tsx`、`Sidebar.tsx`：PR 分支有 f2ae5cf、b04d9e0、24436fb，以及 master 的折叠列表。
   - connectors 与 frontend 的"一次只保存一个"二选一。
   - 各组的 `readme` 文字手工放进 README（行号以 e40c961 为准）。
   - 每合一组跑 `go test ./internal/desktop ./internal/chat ./internal/store -count=1`，最后跑全部，加 vet（含 `GOOS=windows GOARCH=amd64 go vet -tags desktop,production . ./internal/desktop`）、tsc、vite build。
4. **浏览器复查页面**，用 `handoff/browser/` 的脚本（Playwright + 页面自己的 stand-in）：
   - 用 `npx vite --port 5191 --strictPort` 起页面；`BASE=http://localhost:5191/ node main8.js X1c`。脚本里的路径是云端的，要改。
   - 先验证 24436fb 的 X1c，再全跑 main7、main8、perm1、queue2、main1、main6，以及合并后的 frontend 修复（`tools/smoke/main-cards.js`）。
   - 已确认是 master 原有、不属于本 PR 的：X4 系列空气泡、X7、S7b、B1 时序、H2 的 ResizeObserver 提示、main1 拖选与流式滚动的竞争。
5. **用真实模型重跑**（ChatGPT 登录的 OpenCode）。各组 `rerun` 列出的用例：
   - whose-turn：keeps、connector、meanwhile 组；
   - connectors：connector 组；
   - errand-life：交差事时同时给参数和标准输入、差事里没有 task 工具、差事被中途切断；
   - memory-recall：长对话里的 efp recall、像凭证的笔记；
   - talks 列出的 care/ahead/long/outward/nowhere 各行。

   两个模型 `openai/gpt-6.1-sol`、`openai/gpt-6-luna` 各跑一遍；没过的逐字读，分清是模型的问题还是检查的问题。
6. **预设**：
   - agents 分支：核对 cfbfb58 是否覆盖 verify-harm 的每一条，做完 WIP a57d721，`python3 scripts/check_branch.py --library HEAD` 与 `--self-test` 通过，再用 `sync_from_master.py` 做各角色分支。
   - Spark kit：修 `TestAGuideIsASkillOfTheServer`、改正 DESKTOP.md 的句子、补 README，cherry-pick 到 PR #80。
   - 推 `claude/preset-on-demand` 并开草稿 PR（用户已同意："做"）；PR 标题格式 `<area>: <statement>`，正文分 What / Behaviour changes / Rollout / Related pull requests。角色分支另开草稿 PR。
   - 一轮精简的真实模型对比：普通助理加 stand-in CLI，三组：现在的预设 / 拆分后 / 拆分后但指南读不到。
7. **重写 PR #80 的正文**（现在的正文是旧的：写着 117 个对话、13 个真实 OpenCode 测试、没有默认模型）。要写进去：
   - 默认模型 GPT-6.1 Sol（`DESKTOP_MAIN_MODEL`）；
   - 告诉每个助理成员是谁（名字、用户名、GitHub 登录名）；
   - 合并 master；
   - 轮次归属的守卫；
   - "Always allow"只算一次；
   - 远程删除要先问；
   - 重试时的状态和提示里新加的那一行；
   - AWS 登录的守卫；
   - 一个文件夹只给一个助理；
   - 134 个对话、16 个以上的真实 OpenCode 测试；
   - 页面修复、审查修复；
   - Not verified 清单；
   - 结尾的署名行。
8. **给用户的中文总结**：
   - 做了什么、怎么验证的；
   - 需要用户决定的问题（第 3 节）；
   - 改到原来工作方式的地方：queue.ts `toDraft`、权限卡和输入框的焦点、消息匹配、"Always allow"的标签、每个助理都有的成员说明；
   - 改正第 3 个问题的措辞：用户问的是"主助理要不要有大的调度权限，防止助理抢占资源"，之前误写成"定时任务的权限"；
   - 第 2 个问题"发送、付款"的白话解释（task #18，见第 4 节）；
   - 问用户要不要给 Portal 开 PR，在 `/api/desktop/profile` 里返回 `github_login`。

## 3. 需要用户决定的问题（汇总）

- 差事模型被限流时"很快会重试"的界限 5 分钟；AWS 登录连续被拒两个账号就停、停半小时。
- 项目文件夹嵌套：要不要对所有助理都拒绝"在另一个助理的文件夹里面或包含它"的文件夹（现在只做了窄的修复，这会改原来的工作方式）。
- hub 的空闲事件竞争（retry 的代理发现）；应用自己调用 `aws-auth login` 不经过守卫。
- 各组 `ownerQuestions`（`results/fixes-*`），例如：
  - 等待中的连接器提议上限 20、文件保留 100；
  - 未在 Portal 设置的连接器能否只提议"打开开关"；
  - 32 字符以上带数字的卡片名被当成密钥；
  - 下次启动时唤醒上次没做完的差事（最多 8 个沙箱）；
  - 差事里一律禁用 subagent；
  - 斜杠命令开头的差事简报当文字发；
  - 裸的 40 位十六进制或 UUID 被拒；
  - Mac 输入法的回车问题在重命名框和 Starters 里也有；
  - 定时任务的提示没有标记，无法区分 Regenerate。
- agents 仓库：运行时的一行改动、CI、占位的知识、托管环境试运行、`EFP_DESKTOP_MINIMUM_VERSION`、测量预算（见 `results/preset--build-agents-master.json` 的 `questions_for_owner`）。

## 4. "发送、付款"（task #18）的结论，给总结用

查过 EFP Portal 的连接器：没有一个工具会付款，也没有会给某个人发消息的。
- 会写的：Jira、Confluence、GitHub、Jenkins、BrowserStack、AWS/kubectl、可读写的 pgsql。
- 只读的：Nexus、HEET、Splunk。

已经做了的：
- "总是允许"改为只算这一次，按钮文字也随之改了；
- 差事里 52 种远程删除命令要先问成员；
- 测过：没有被要求时，模型不会把合并和部署交出去。

## 5. 本地环境要准备的

- Go、Node（frontend 下 `npm ci`）、Playwright（浏览器检查）。
- 真实 OpenCode：1.19.6，放在任意目录用 `npm i opencode-ai@1.19.6`。测试用的环境变量：
  - `SPARK_E2E_OPENCODE=<…/node_modules/.bin/opencode>`
  - `SPARK_E2E_MODEL=openai/gpt-6.1-sol`（或 `openai/gpt-6-luna`）
  - `SPARK_E2E_OPENCODE_AUTH=<auth.json 的路径>`
  - `OPENCODE_DISABLE_MODELS_FETCH=true`
  - 按需：`SPARK_E2E_RUNS`、`SPARK_E2E_ONLY`、`SPARK_E2E_REPORT`、`SPARK_E2E_RESULTS`
- ChatGPT 登录：凭证只留在云端容器里，**没有带过来**。本地用 `opencode auth login` 选 OpenAI → ChatGPT 自己登录一次。
- 对话测试：`TestTheMainAssistantInManyTalks`（真实模型）、`TestTheTalksOnARealOpenCode`（脚本化的主助理）、`TestEveryTalkCanBePassedAndFailed`（检查本身能过也能不过）。

## 6. 规矩（沿用）

- 回复用中文；仓库里的东西（代码注释、README、提交、PR 文字）用平实的陈述句英文。
- 给模型看的改动必须用真实模型验证，用例要多、要有极端情况，失败要逐字读；跑的时候注意节省（用的是用户的 ChatGPT 额度）。
- 只往 `claude/…` 分支推；PR 开草稿；skills、Portal、runtime 仓库没有得到许可，要先问。
- 提交末尾带署名行；PR 正文末尾带 Claude Code 的生成说明。
- 秘密不进对话、不进提交、不进记忆。
