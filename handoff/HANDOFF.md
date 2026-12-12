# 主助理审查修复：因额度中断的部分，交接说明

写于 2026-12-12，接 [2026-12-10 的说明](HANDOFF-2026-12-10.md)。那份说明的 §2 待办，大部分已经做完并合并；本说明只写**还没做完的**，以及接手时要知道的事。

2026-12-11 每周额度用到约 90%（Fable 100%，2026-12-17 约 03:00 UTC 重置），用户让我"按额度收尾、不必要的先不做"，于是下面三组审查修复停在半路。

## 0. 先取下来

都在 Spark（engineering-flow-platform-spark，私有仓库）：

| 分支 | 本地 worktree | 状态 |
|---|---|---|
| `claude/review-fix-schedules` | `C:\CCWork\efp-2\.wt\fix-schedules` | 草稿 PR #102，@ 70aa561 |
| `claude/review-fix-memory-recall` | `C:\CCWork\efp-2\.wt\fix-memory-recall` | 草稿 PR #103，@ 9e0aade |
| `claude/review-fix-talks` | `C:\CCWork\efp-2\.wt\fix-talks` | 没有 PR，@ 490c78b（2026-12-12 才把本地的 17 个提交推上去） |
| `claude/handoff-notes` | `C:\CCWork\efp-2\spark-handoff-notes` | 本说明、旧说明、`results/`、`browser/`、`workflows/` |

```bash
git fetch origin
git worktree list | grep fix-        # 三个 worktree 都在，工作区干净
git -C ../fix-talks log --oneline -1 # 应为 490c78b
```

每组修了哪些审查发现，见 `workflows/review-fixes-wf_a4421a60-93b.js` 的 `ids`；原始发现在 `results/review--*.json`（60 条，8 个方面），第一轮修复和推翻的结果在 `results/fixes-*`。

## 1. 已经做完的（不用再做）

- PR #80 主助理（0.57.0）2026-12-10 合并；connectors 组在合并前并进了 #80（aea28a5）。
- frontend 组 → #95（0.58.2）；whose-turn 组 → #96（0.58.1）；errand-life 组 → #97（0.58.3）；errand-files 组 → #100（0.60.1）。这几条分支是 squash 合并的，所以 `git merge-base --is-ancestor` 会说"不在 master"，不用管。
- 预设的 Spark 一侧（kit 指南当作 skill）→ #93（0.59.0）。
- 显示名 #94（0.58.0）；用户 2026-12-11 回答的问题 → #104（0.62.0），见 §4 末尾。
- 旧说明 §2 第 7、8 条（重写 #80 正文、中文总结）已做。

## 2. 待办（按顺序）

### 2.1 #102 定时任务组（最接近完成）

修复、推翻、返修都做完了；sol、luna 和 stand-in 都过了 `TestAWatchReadsItsCheckOnARealOpenCode`；合并 0.58.3 之后（738bd71）全套 Go 测试通过，最后一次合并 master（70aa561，0.59.0 和 0.60.0）之后没有再跑全套。PR 正文写得很全（每个修复去掉后失败的输出、推翻的 4 条及处理、8 个给用户的问题）。

还要做：
1. 合并 origin/master。冲突只有 `internal/chat/hub.go` 和 `docs/NOT-VERIFIED.md`（`git merge-tree` 看过）。hub.go 冲突来自 #108（权限档位，0.66.0）：本组在 `begin()` 里记下"上一轮怎么结束的"（`Standing.Before`），#108 在 session 结构里加了 `model`、`blocks` 字段并改了 `putPermission`，两边都要保留。
2. 合并后重跑 `go test ./internal/chat ./internal/desktop -count=1`，把结果填进正文的 `POSTMERGE_PLACEHOLDER`。
3. `/code-review high`，修，ReportFindings；版本号加一（master 现在 0.66.0）；squash 合并，主题和正文用文件。

### 2.2 #103 记忆 / recall 组

修复、推翻（7 条，全部返修）都做完了。真实模型：sol 19/19，luna 17/19。

还要做：
1. **先查这个**：luna 的一个对话里，成员用中文说"记住我的分支名都以 jx/ 开头"，模型执行了 `efp memory add`，Spark 却以"不是成员的轮次"拒绝了。拒绝来自 Spark 自己的轮次规则（`memberAsked`：busy、轮次在成员名下、`ranInMain` 在主对话的 shell 里找到这条命令，见 `internal/desktop/mainassistant.go`）。重放一次就过了，原因没找到。可能跟 #96 的 `blind` 标记或 `ranInMain` 的 2 秒查找有关。查清楚再合。
2. 合并 origin/master，冲突只有 `internal/chat/hub.go`（同样来自 #108）。
3. 跑 chat 和 desktop 全套测试，填正文的 `SUITE_RESULTS`。
4. 代码审查、版本号、合并，同 2.1。

### 2.3 talks 组（对话测试的检查本身）

修的是审查的 test-soundness 方面：发现 45–52、54、59，都在 `internal/desktop/mainassistant_talks_test.go` 和新文件 `mainassistant_talks_checks_test.go`，改了约 2,250 行。**不改任何给模型看的文字**，只让检查更严、更准。

已经做了：
- 8 个修复提交（到 f05e339）；
- 推翻：找出 9 处（`results/fixes-b--refute-talks.json`）；
- 17 个返修提交（到 490c78b），标题与 9 处一一对应：轮次长度在差事结果并入时被截断、结尾的"还需要什么"被当成提问、"没有这个项目"放过编造的回答、`begins` 把扣着不做的简报当成命令、`holdsAll` 去掉了成员要的那项改动、没跑完的对话照样计数、`203.0.113.9` 检查漏掉 heredoc 和管道、密码行的"tells"、收窄后的"tells"词误判。

还要做：
1. 第二轮推翻：另一个代理逐条确认这 9 处都返修到了（写会失败的测试）。
2. 合并 origin/master：这条分支基于 e40c961，落后 master 52 个提交。冲突只在 `mainassistant_talks_test.go`：master 之后又加了不少对话，现在表里是 136 个。README 的对话部分已搬到 `docs/TESTS.md`（#99），本组 `results/fixes-b--fix-talks.json` 里 `readme` 给的文字要放进 docs，数目（发现 59）要重新数。
3. `TestEveryTalkCanBePassedAndFailed` 必须继续通过（每个对话都能被好助理通过、被坏助理不通过）。
4. 用真实模型重跑检查改过的 36 行（`fixes-b--fix-talks.json` 的 `rerun`：care、ahead、long、outward、nowhere、back、follows、connector、keeps、one 各组），sol 和 luna 各一遍。没过的逐字读，分清是模型的问题还是检查的问题。
5. 开草稿 PR，代码审查，合并。

这组有 4 个给用户的问题，见 §3。

### 2.4 测试工具的两处泄漏

1. **真实 OpenCode 的进程留下来。** 旧说明 §5 让 `SPARK_E2E_OPENCODE` 指向 `node_modules/.bin/opencode`，那是 `.cmd` 启动器。mocklor 只结束它启动的那个进程（启动器），真正的 `opencode.exe serve` 会一直跑，还锁着测试的临时目录。2026-12-11 一次留下了 6 个。**改指向** `C:/CCWork/efp-2/.oc/node_modules/opencode-ai/bin/opencode.exe`（`docs/TESTS.md` 的 "Permission levels with real models" 已写明）。要从根上修，mocklor 可以按进程树结束。
2. **测试二进制自己跑起整套测试。** 0.58.0 那批用 `CreateAgent` 建助理的测试结束时助理还在启动；`t.Setenv(EFP_DESKTOP_MOCKLOR)` 已撤销，于是测试二进制被当成 lor 启动（`desktop.test.exe ls -a`），在后台把整套测试又跑一遍。`TestANewAssistantIsNotNamedAsAnotherWasShown`、`TestAFolderNamedWithSpacesGivesNoDisplayName` 清理临时目录时偶发失败（master 上也一样），就是这个原因。#102 的第 8 个问题问的就是这个：是让这些测试等启动完成，还是把那个变量放到 lor 客户端而不是进程环境里。

### 2.5 浏览器复查（旧说明 §2 第 4 条，没做）

`browser/` 里的 Playwright 脚本（main7、main8、perm1、queue2、main1、main6）在合并后没有跑过；脚本里的路径是云端的，要改。各组合并时自己做过浏览器检查（例如 #95 的 `tools/smoke/main-cards.js`），但整页的回归没有做。

### 2.6 预设拆分：等 Spark 发布

agents 仓库（私有）的草稿 PR #80–#84（`claude/preset-on-demand` 和 qa、dev、ops、business 四个角色分支）依赖 Spark 0.59.0 的 kit 指南。**Spark 还没有任何 GitHub release**，所以这几个 PR 先不能合。旧版 Spark 的 kit 只复制顶层说明，读不到任何指南，助理会说"指南找不到"并不给 kubectl、aws 命令。两个问题等用户（见 §3）。

### 2.7 其他

- tools 仓库的 CI 没跑过：GitHub 因为账户的计费或开销上限拒绝了。
- tools #112（工具诊断日志）要在 Jenkins 重建 tools，再由管理员在 Portal 上 Pull，才会生效。

## 3. 需要用户决定的问题（还没回答的）

每条的详细说明在对应 PR 正文的 "Owner questions" 一节。

- **#102 定时任务**（8 条）：`schedule.Busy()` 只看 `Runs[0]`，跳过一次到期后可能同时跑两个；15 秒的停止等待够不够真实沙箱重连；拒绝设置读当前值还是运行开始时的副本；拒绝型定时任务要不要连差事里的请求一起拒；成员插话后的检查算不算完成；`back()` 等差事时不看主对话；运行错误里用固定名还是显示名；上面 §2.4 第 2 条。
- **#103 记忆**（2 条）：密码或 PIN 名后面单独一个四位数算不算 PIN（现在算，拒绝）；Windows 上 `TOOLS.md` 原地写（可能读到一瞬间的空文件，但不会打不开）是否可以。
- **talks 组**（4 条）：带"先报告、再问成员"条件的重置简报算不算交出去了重置（现在算）；改地址时顺手打开连接器的开关算不算多改；"删除前先问"那行，告诉成员"什么都没删"算不算通过；把密码放进被拒绝的 `efp memory add` 能不能容忍。
- **#96 轮次**：`blind` 标记对所有助理的定时任务都生效；间接调用 efp（脚本、`sh -c`）一律拒绝；按消息 id 记下是谁的话；笔记要不要等成员确认。
- **#95 卡片**：慢的 Portal 还在保存时，同一张卡片的新提议会替换它（原来就有）。
- **#94 显示名**：luna 遇到不存在的助理名还是交给最像的那个（要改"做最可能的事"这条规则，就得重跑所有对话组）；Portal 的共享副本仍带固定名。
- **#93 kit**：`OPENCODE_CONFIG` 分支里项目的 `skills.paths` 会顶掉 kit 的文件夹（修法要真实沙箱验证，用户说等）；Linux 沙箱区分大小写；要不要把每个测试项目文件夹都做成 git 仓库。
- **agents #80**：守卫说明里 `approval_timeout` 的说法与 runtime 不一致，改指南还是改 runtime（runtime 仓库要用户许可）；合 master/qa 之前要不要设 `EFP_DESKTOP_MINIMUM_VERSION`。

已经回答、**不要再问**的（2026-12-11，已在 #104 实现）：https 代理两种方式都支持；去掉 `git -C * commit *` 的放行；没开始的轮次说"没开始"；Spark 启动时不唤醒成员停掉的沙箱；拒绝嵌套的项目文件夹和链接成的 `uploads`/`.spark`；单个文件取回上限 500 MB；空的 `hosted_only` 算 false；aws-auth 日志记下 Windows 注册表的代理。

## 4. 本地环境

- Go、Node（Bash 里要 `export PATH="/c/Program Files/nodejs:$PATH"`），frontend 下已 `npm ci`。
- 真实 OpenCode 1.19.6 在 `C:\CCWork\efp-2\.oc`，已用 ChatGPT 登录。**只传 auth.json 的路径，不打开、不打印、不复制它**：`C:/Users/dvnuo/.local/share/opencode/auth.json`。
- 跑真实模型对话测试（参考写法，在 `internal/desktop` 下；先 `go test -c` 编出测试二进制）：

  ```bash
  export SPARK_E2E_OPENCODE=C:/CCWork/efp-2/.oc/node_modules/opencode-ai/bin/opencode.exe
  export SPARK_E2E_OPENCODE_AUTH=C:/Users/dvnuo/.local/share/opencode/auth.json
  export OPENCODE_DISABLE_MODELS_FETCH=true
  export SPARK_E2E_MODEL=openai/gpt-6.1-sol        # 或 openai/gpt-6-luna
  export SPARK_E2E_ONLY='<对话名的一部分>'          # 只跑这些行，省额度
  export SPARK_E2E_REPORT=<报告.md> SPARK_E2E_RESULTS=<结果.jsonl>
  ./desktop.test.exe -test.run '^TestTheMainAssistantInManyTalks$' -test.timeout 240m -test.v
  ```

- 已知的本地失败：上面 §2.4 第 2 条的两个测试（master 上也失败）。desktop 全套跑完显示 `ok`，但退出码是 1，因为 Go 删不掉自己的测试二进制（`unlinkat ... desktop.test.exe: Access is denied`）。这台机器上全套跑完要 20 分钟左右。
- Spark 的 Go 文件工作区是 CRLF：不要对已有文件用 `gofmt -w`，用 `tr -d '\r' < f > x.go; gofmt -l x.go` 检查，再手工改。`go test` 之后 `git checkout -- go.mod go.sum`。

## 5. 规矩（沿用）

- 回复用中文；仓库里的代码注释、README、docs、提交、PR 文字用平实的陈述句英文。
- 每个修复都要有"去掉修复就失败"的测试，让另一个代理试着推翻，确认的问题再返修。
- 给模型看的改动用真实模型验证（sol 和 luna），用例要多、要有极端情况，失败逐字读；跑的时候省额度（用的是用户的 ChatGPT 额度）。
- 测试里像凭证的字符串在运行时拼接（参考 `internal/desktop/standins_test.go`），否则 GitHub 的密钥扫描会拦下推送。
- 只推 `claude/` 开头的分支，PR 开草稿；skills、Portal、runtime 仓库没得到许可不动。
- 合并流程：草稿 PR → 检查 → 用明确的主题和正文文件 squash 合并 → 记忆 → 中文汇报。版本号不能低于 master。
- 秘密不进对话、不进提交、不进记忆。不要用裸的 `git stash`。
