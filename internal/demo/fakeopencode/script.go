package fakeopencode

import (
	"regexp"
	"strings"
)

// Characters written differently in Traditional and Simplified Chinese, in
// their Traditional form: one of them in a message means the user writes
// Traditional, and the scripted reply follows.
const traditionalOnly = "這個們來時說國會學對發經點麼還沒進種現開關長問間題實體樣應當過動機電與業義東車書馬門見頁風飛魚鳥龍" +
	"幫專項檔測試單為請給話訊設後讓邊裏裡處將無總結構護變讀寫錄錯誤執運轉輸鍵選擇顯標準確認識別類狀態網絡線連數據庫資夾" +
	"檢詢擊雙該雖蓋層級權許則範圍內僅剛啟終雲遠倉儲傳記載複製刪擬歷幾"

func traditional(text string) bool { return strings.ContainsAny(text, traditionalOnly) }

// say picks the reply in the user's language: Simplified Chinese, Traditional
// Chinese (Hong Kong vocabulary, as in the app's own interface) or English.
func (r *run) say(hans, hant, en string) string {
	switch {
	case r.hant:
		return hant
	case r.zh:
		return hans
	}
	return en
}

// play picks a script from what the user wrote. It returns an error text for
// the turn that is scripted to fail.
func (r *run) play(text string) string {
	say := r.say
	switch {
	case strings.Contains(text, "[DONE]") && strings.Contains(text, "[WAITING]"):
		// A watch of Spark's scheduled conversations: the first check finds
		// the build going, every check after it finds it over.
		again := strings.HasPrefix(strings.TrimSpace(text), "Check it again now")
		output := `{"number":483,"building":true,"result":null,"progress":40,"stage":"integration tests"}`
		if again {
			output = `{"number":483,"building":false,"result":"SUCCESS","tests":{"total":1207,"failed":0}}`
		}
		_ = r.stream("reasoning", say("查一下这次构建现在的状态。", "查看這次建置現在的狀態。", "Look up where the build stands now.")) &&
			r.tool("bash", obj{"command": "jenkins build status release-build 483", "description": "Read the build's status"},
				"jenkins build status release-build 483", output, nil) &&
			r.stream("text", map[bool]string{
				false: say("构建 #483 还在跑，现在在集成测试阶段。\n\n[WAITING] 构建 #483 进行到约 40%（集成测试）。",
					"建置 #483 仍在進行，現在是整合測試階段。\n\n[WAITING] 建置 #483 進行到約 40%（整合測試）。",
					"Build #483 is still running; it is in the integration tests now.\n\n[WAITING] Build #483 is at about 40% (integration tests)."),
				true: say("构建 #483 已经跑完。\n\n[DONE] 构建 #483 通过：1207 个测试，0 个失败。",
					"建置 #483 已經完成。\n\n[DONE] 建置 #483 通過：1207 個測試，0 個失敗。",
					"Build #483 has finished.\n\n[DONE] Build #483 passed: 1,207 tests, 0 failures."),
			}[again])

	case mentions(text, "(sent by spark for the assistant", "（由 spark 代助手"):
		// The outcome of an errand, which Spark sent into the main assistant's
		// conversation: the other assistant's words, passed on to the member.
		// First, since those words may hold anything the cases below look for.
		who := between(text, "for the assistant “", "”")
		if who == "" {
			who = between(text, "代助手「", "」")
		}
		_ = r.stream("reasoning", say("这是交办回来的结果，核对一下再告诉成员。", "這是交辦回來的結果，核對一下再告訴成員。",
			"This is an errand's outcome. Check it against what was asked, then tell the member.")) &&
			r.stream("text", say(
				"**"+who+"** 那边有结果了，它的回复折叠在上面那条消息下面。\n\n> 这是演示模式的预设回答；真实的主助手会核对结果，再把要点告诉你。\n",
				"**"+who+"** 那邊有結果了，它的回覆摺疊在上面那則訊息下面。\n\n> 這是示範模式的預設回答；真實的主助手會核對結果，再把重點告訴你。\n",
				"**"+who+"** is back with a result: its reply is folded under the message above.\n\n> This is a scripted answer of the demo mode; a real main assistant checks the result and tells you what matters.\n"))

	case mentions(text, "交给", "交給", "交办", "交辦", "委派", "hand over", "hand it", "hand this", "delegate") &&
		!mentions(text, "(sent by the member's main assistant", "（由成员的主助手", "（由成員的主助手"):
		// Work for another assistant: the main assistant hands it over with
		// efp assistant, and Spark sends the reply back into this conversation.
		if !r.stream("reasoning", say("这件事交给别的助手做：先看有哪些助手，再用 efp assistant send 交办，不用等它。",
			"這件事交給別的助手做：先看有哪些助手，再用 efp assistant send 交辦，不用等它。",
			"This is work for another assistant: see which there are, hand it over with efp assistant send, and do not wait for it.")) {
			break
		}
		listed, succeeded, going := r.hostTool("See the member's other assistants", "efp", "assistant", "list")
		if !going {
			break
		}
		who := ""
		if succeeded {
			who = firstListed(listed)
		}
		if who == "" {
			reason := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(listed), "efp:"))
			r.stream("text", say("没能交办出去：\n\n> "+reason+"\n\n只有主助手能把工作交给别的助手，而且要先有别的助手。\n",
				"未能交辦出去：\n\n> "+reason+"\n\n只有主助手可以把工作交給別的助手，而且要先有別的助手。\n",
				"The work could not be handed over:\n\n> "+reason+"\n\nOnly the main assistant hands work to the others, and there has to be another one.\n"))
			break
		}
		output, succeeded, going := r.hostTool("Hand the work to "+who, "efp", "assistant", "send", who, short(text, 400))
		switch {
		case !going:
		case succeeded:
			r.stream("text", say(
				"我把这件事交给了 **"+who+"**，它在自己的项目里做。做完后 Spark 会把它的回复送到这个对话里，你可以接着跟我说别的。",
				"我把這件事交給了 **"+who+"**，它在自己的項目裏做。做完後 Spark 會把它的回覆送到這個對話裏，你可以接着跟我說別的。",
				"I handed this to **"+who+"**, which works on it in its own project. Spark sends its reply into this conversation when it is done; meanwhile you can go on with me."))
		default:
			r.stream("text", say("没能交办出去：\n\n> "+strings.TrimSpace(output), "未能交辦出去：\n\n> "+strings.TrimSpace(output),
				"The work could not be handed over:\n\n> "+strings.TrimSpace(output)))
		}

	case mentions(text, "jira") && mentions(text, "connector", "连接器", "連接器") &&
		(webAddress(text) != "" || mentions(text, "token", "令牌", "權杖")):
		// A change to the member's Jira connector: the main assistant proposes
		// it with efp connector, and the member saves it on the card Spark
		// shows. A token is asked for on the card and is in no command.
		if !r.stream("reasoning", say("这是要改连接器的设置：用 efp connector 提议，成员在卡片上保存后才生效。令牌不写进命令。",
			"這是要改連接器的設定：用 efp connector 提議，成員在卡片上儲存後才生效。權杖不寫進指令。",
			"This is a change to a connector: propose it with efp connector, and it holds once the member saves it on the card. A token goes in no command.")) {
			break
		}
		args := []string{"efp", "connector", "propose", "jira", "--card", "main"}
		address := webAddress(text)
		if address != "" {
			args = append(args, "url="+address)
		} else {
			args = append(args, "--ask", "token")
		}
		output, succeeded, going := r.hostTool("Propose the change for the member to save", args...)
		switch {
		case !going:
		case succeeded && address != "":
			r.stream("text", say(
				"我提议把 Jira（main）的地址改成 "+address+"。现在什么都还没改：请在下面的卡片上保存，或者不要它。",
				"我提議把 Jira（main）的地址改成 "+address+"。現在甚麼都還沒改：請在下面的卡片上儲存，或者不要它。",
				"I proposed changing the address of Jira (main) to "+address+". Nothing has changed yet: save it on the card below, or decline it there."))
		case succeeded:
			r.stream("text", say(
				"我提议给 Jira（main）换一个新的 API 令牌。请在下面的卡片上输入并保存：令牌不该写在对话里，写在这里的内容会留在记录中。",
				"我提議為 Jira（main）換一個新的 API 權杖。請在下面的卡片上輸入並儲存：權杖不應寫在對話裏，寫在這裏的內容會留在記錄中。",
				"I proposed a new API token for Jira (main). Type it on the card below and save: a token does not belong in the conversation, where what is written stays in its record."))
		default:
			r.stream("text", say("没能提议这项修改：\n\n> "+strings.TrimSpace(output),
				"未能提議這項修改：\n\n> "+strings.TrimSpace(output),
				"The change could not be proposed:\n\n> "+strings.TrimSpace(output)))
		}

	case mentions(text, "模拟错误", "模擬錯誤", "simulate error"):
		if r.stream("reasoning", say("用户想看出错时的样子。", "用戶想看看出錯時的樣子。", "The user wants to see what a failure looks like.")) {
			r.pause(10)
		}
		return say("模型服务返回 503：上游暂时不可用（这是演示模式里预设的错误）。",
			"模型服務傳回 503：上游暫時無法使用（這是示範模式裏預設的錯誤）。",
			"The model service answered 503: upstream unavailable (a scripted error of the demo mode).")

	case mentions(text, "模拟重试", "模擬重試", "simulate retry"):
		// A model that pushes back: OpenCode asks it again by itself and says
		// so meanwhile, and the turn goes on when the model answers.
		_ = r.stream("reasoning", say("用户想看模型服务繁忙、自动重试时的样子。", "用戶想看看模型服務繁忙、自動重試時的樣子。",
			"The user wants to see a model service that pushes back and is retried.")) &&
			r.retry("Provider is overloaded", 3) &&
			r.stream("text", say(
				"模型服务刚才繁忙，自动重试了 3 次才答复，这一轮照常做完了。\n\n> 这是演示模式里预设的重试；真实的助手遇到限流或过载时，也是这样自己重试，不用你做什么。\n",
				"模型服務剛才繁忙，自動重試了 3 次才回覆，這一輪照常完成了。\n\n> 這是示範模式裏預設的重試；真實的助手遇到限流或過載時，也是這樣自行重試，不用你做甚麼。\n",
				"The model service pushed back just now and answered at the third retry; the turn went on as usual.\n\n> This is a scripted retry of the demo mode; a real assistant is retried the same way when its model is rate limited or overloaded, with nothing for you to do.\n"))

	case strings.HasPrefix(strings.TrimSpace(text), "/"):
		name := strings.Fields(strings.TrimPrefix(strings.TrimSpace(text), "/"))[0]
		_ = r.stream("reasoning", say("这是一个技能调用，先读技能说明再动手。", "這是使用技能的要求，先讀技能說明再動手。",
			"This is a skill call. Read the skill first, then act.")) &&
			r.tool("skill", obj{"name": name}, name, "Loaded skill: "+name, nil) &&
			r.tool("read", obj{"filePath": "/workspace/README.md"}, "README.md", "# Demo project\n\nA small service used by the demo mode.\n", nil) &&
			r.stream("text", say(
				"已按技能 **"+name+"** 的步骤处理完。\n\n1. 读取了技能说明\n2. 查看了项目里的 `README.md`\n3. 下面是结果\n\n> 这是演示模式的预设回答；接上真实沙盒后，这里是技能的实际输出。\n",
				"已按技能 **"+name+"** 的步驟處理完成。\n\n1. 讀取了技能說明\n2. 查看了項目裏的 `README.md`\n3. 結果如下\n\n> 這是示範模式的預設回答；接上真實沙盒後，這裏是技能的實際輸出。\n",
				"Done, following the steps of the **"+name+"** skill.\n\n1. Read the skill\n2. Looked at `README.md` in the project\n3. The result is below\n\n> This is a scripted answer of the demo mode; with a real sandbox this is the skill's own output.\n"))

	case mentions(text, "截图", "截圖", "screenshot", "图片", "圖片", "picture"):
		// The read tool on a picture; GitHub Copilot is then sent it with
		// the next request, and turns it down unless the configuration says
		// the model takes text only, when OpenCode sends a line instead.
		if !r.stream("reasoning", say("先打开截图看看。", "先打開截圖看看。", "Open the screenshot first.")) || !r.readPicture() {
			break
		}
		model := modelOf(obj{"providerID": r.msg.Info["providerID"], "modelID": r.msg.Info["modelID"]})
		switch {
		case !strings.HasPrefix(model, "github-copilot/"):
			r.stream("text", say("截图里是登录页，用户名和密码两个输入框，下面是蓝色的“登录”按钮。",
				"截圖裏是登入頁，有用戶名稱和密碼兩個輸入框，下面是藍色的「登入」按鈕。",
				"The screenshot shows a sign-in page: a user name and a password box, and a blue Sign in button below them."))
		case r.s.textOnly(model):
			r.stream("text", say("我用的这个模型看不到图片，没法读这张截图。可以用 inspect-image 看，或者告诉我上面写了什么。",
				"我用的這個模型看不到圖片，無法讀這張截圖。可以用 inspect-image 看，或者告訴我上面寫了甚麼。",
				"The model I am on cannot see pictures, so I could not read the screenshot. inspect-image can look at it, or tell me what it shows."))
		default:
			return copilotRefusal
		}

	case mentions(text, "问我", "問我", "ask me"):
		if !r.stream("reasoning", say("有两种做法，先问用户要哪一种。", "有兩種做法，先問用戶要哪一種。",
			"There are two ways to do this. Ask the user which one.")) {
			break
		}
		answers, answered, going := r.question([]obj{{
			"question": say("发布说明要按哪个环境来写？", "發佈說明要按哪個環境來寫？", "Which environment should the release notes be written for?"),
			"header":   say("环境", "環境", "Environment"),
			"options": []obj{
				{"label": say("预发布", "預發佈", "Staging"), "description": say("现在部署在预发布环境的版本", "現在部署在預發佈環境的版本", "The build that is on staging now")},
				{"label": say("生产", "正式環境", "Production"), "description": say("上周上线的版本", "上星期上線的版本", "What went live last week")},
			},
		}})
		if !going || !answered {
			break // a dismissed question ends the turn, as it does with a real agent
		}
		choice := say("（没有选择）", "（沒有選擇）", "(nothing chosen)")
		if len(answers) > 0 && len(answers[0]) > 0 {
			choice = strings.Join(answers[0], say("、", "、", ", "))
		}
		r.stream("text", say(
			"好，按 **"+choice+"** 来写。\n\n> 这是演示模式的预设回答；真实的助手会带着你的选择继续工作。\n",
			"好，按 **"+choice+"** 來寫。\n\n> 這是示範模式的預設回答；真實的助手會帶着你的選擇繼續工作。\n",
			"Right, **"+choice+"** it is.\n\n> This is a scripted answer of the demo mode; a real assistant goes on with your choice in mind.\n"))

	case mentions(text, "报告", "報告", "report"):
		if !r.stream("reasoning", say("把报告和数据写进 output 文件夹。", "把報告和數據寫進 output 資料夾。", "Write the report and its data into the output folder.")) {
			break
		}
		if !r.s.writeReport() {
			return say("没有项目文件夹可写。", "沒有項目資料夾可寫。", "There is no project folder to write to.")
		}
		_ = r.tool("write", obj{"filePath": "/workspace/output/report.html", "content": reportFiles["output/report.html"]}, "output/report.html", "Wrote file successfully.", nil) &&
			r.stream("text", reportReply(say("报告写好了：", "報告寫好了：", "The report is written:")))

	case mentions(text, "push", "commit", "推送", "提交", "许可", "許可", "permission"):
		command := "git push origin HEAD"
		allowed := false
		ok := r.stream("reasoning", say("推送会改动远端仓库，按策略要先问用户。", "推送會改動遠端儲存庫，按政策要先問用戶。",
			"Pushing changes the remote, so policy says to ask first.")) &&
			r.tool("bash", obj{"command": "git status --short", "description": "Show changed files"}, "git status --short",
				" M src/server.go\n M src/server_test.go\n", nil) &&
			r.tool("bash", obj{"command": command, "description": "Push the current branch"}, command,
				"To github.example.com:demo/project.git\n   3f2a1c9..8d4e7b0  HEAD -> feature/demo\n",
				func(callID string) bool { allowed = r.permission("bash", command, callID); return allowed })
		if ok && allowed {
			r.stream("text", say("已推送当前分支。\n\n- 改动文件：`src/server.go`、`src/server_test.go`\n- 远端分支：`feature/demo`\n",
				"已推送目前的分支。\n\n- 改動的檔案：`src/server.go`、`src/server_test.go`\n- 遠端分支：`feature/demo`\n",
				"Pushed the current branch.\n\n- Changed files: `src/server.go`, `src/server_test.go`\n- Remote branch: `feature/demo`\n"))
		} else if ok {
			r.stream("text", say("好的，没有推送。改动还留在本地，需要时再告诉我。",
				"好的，沒有推送。改動仍留在本機，需要時再告訴我。",
				"Understood, nothing was pushed. The changes are still local; tell me when you want them pushed."))
		}

	case mentions(text, "每天", "每日", "every morning", "every day") &&
		!mentions(text, "(sent by the schedule", "（由定时任务", "（由定時任務"):
		// Something to do on a schedule: Spark's efp schedule proposes it, and
		// the member confirms it on the card Spark shows. What a run sends back
		// says which schedule sent it, and is not proposed again.
		if !r.stream("reasoning", say("这是定时要做的事：用 efp schedule 提议，成员确认后才开始。不能用 crontab。",
			"這是定時要做的事：用 efp schedule 提議，成員確認後才開始。不能用 crontab。",
			"This is for a schedule: propose it with efp schedule, which starts once the member confirms. Not crontab.")) {
			break
		}
		prompt := say("汇总昨天 Confluence 和 Jira 上与我有关的更新：新建和更新的页面、分配给我的和我关注的工单，按重要程度列出。",
			"總結昨天 Confluence 和 Jira 上與我有關的更新：新建和更新的頁面、分配給我和我關注的工單，按重要程度列出。",
			"Sum up yesterday's Confluence and Jira updates that concern me: pages created and changed, tickets assigned to me or that I watch, most important first.")
		name := say("每日 Confluence 和 Jira 汇总", "每日 Confluence 和 Jira 總結", "Daily Confluence and Jira sum-up")
		output, succeeded, going := r.hostTool("Propose a schedule for the member to confirm",
			"efp", "schedule", "add", prompt, "--when", "first-use from 08:00 weekdays", "--name", name)
		switch {
		case !going:
		case succeeded:
			r.stream("text", say(
				"我提议了一个定时任务：工作日每天早上 8 点后你第一次用电脑时，在这个对话里汇总昨天的 Confluence 和 Jira。请在下面的卡片上确认，它才会开始。",
				"我提議了一個定時任務：工作日每天早上 8 點後你第一次用電腦時，在這個對話裡總結昨天的 Confluence 和 Jira。請在下面的卡片上確認，它才會開始。",
				"I proposed a schedule: on weekdays, the first time you are at the computer after 08:00, I sum up yesterday's Confluence and Jira here. Confirm it on the card below and it starts."))
		default:
			r.stream("text", say("没能提议定时任务：\n\n> "+strings.TrimSpace(output),
				"未能提議定時任務：\n\n> "+strings.TrimSpace(output),
				"The schedule could not be proposed:\n\n> "+strings.TrimSpace(output)))
		}

	case mentions(text, "本机", "本機", "this pc", "my pc", "efp jira"):
		if !r.stream("reasoning", say("Jira 在成员的网络里，沙盒连不上；用 Spark 在成员电脑上运行的 jira 工具。",
			"Jira 在成員的網絡裏，沙盒連不上；使用 Spark 在成員電腦上執行的 jira 工具。",
			"Jira sits on the member's network, which the sandbox cannot reach: use the jira tool that Spark runs on the member's PC.")) {
			break
		}
		output, succeeded, going := r.hostTool("List open issues with the jira tool on the member's PC",
			"jira", "issue", "list", "--project", "DEMO", "--json")
		switch {
		case !going:
		case succeeded:
			r.stream("text", say(
				"这是在你的电脑上、用你自己的网络查到的 3 个未完成工单：\n\n| 工单 | 标题 | 状态 |\n|---|---|---|\n| DEMO-128 | 登录页在代理后超时 | 进行中 |\n| DEMO-131 | 夜间导出漏掉最后一小时 | 待办 |\n| DEMO-140 | 升级构建镜像 | 评审中 |\n",
				"這是在你的電腦上、用你自己的網絡查到的 3 張未完成工單：\n\n| 工單 | 標題 | 狀態 |\n|---|---|---|\n| DEMO-128 | 登入頁在代理之後逾時 | 進行中 |\n| DEMO-131 | 夜間匯出漏掉最後一小時 | 待辦 |\n| DEMO-140 | 升級建置映像 | 審閱中 |\n",
				"Three open tickets, looked up on your PC over your own network:\n\n| Ticket | Summary | Status |\n|---|---|---|\n| DEMO-128 | Login page times out behind the proxy | In Progress |\n| DEMO-131 | Nightly export misses the last hour | To Do |\n| DEMO-140 | Upgrade the build image | In Review |\n"))
		default:
			reason := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(output), "efp:"))
			r.stream("text", say(
				"jira 工具没有运行：\n\n> "+reason+"\n\n请在 Spark 左侧的“连接器”里登录 Portal 并打开 Jira，然后再让我试一次。\n",
				"jira 工具沒有執行：\n\n> "+reason+"\n\n請在 Spark 左側的「連接器」登入 Portal 並開啟 Jira，然後再讓我試一次。\n",
				"The jira tool did not run:\n\n> "+reason+"\n\nSign in to the Portal and switch Jira on under Connectors in Spark, then ask me again.\n"))
		}

	case mentions(text, "jira", "confluence", "工单", "工單", "ticket"):
		_ = r.stream("reasoning", say("通过 MCP 查 Jira，不直接访问站点。", "透過 MCP 查詢 Jira，不直接存取網站。",
			"Query Jira through MCP, not the site itself.")) &&
			r.tool("mcp-jira_search", obj{"query": "project = DEMO AND status != Done ORDER BY updated DESC"}, "Search Jira",
				`[{"key":"DEMO-128","summary":"Login page times out behind the proxy","status":"In Progress"},{"key":"DEMO-131","summary":"Nightly export misses the last hour","status":"To Do"},{"key":"DEMO-140","summary":"Upgrade the build image","status":"In Review"}]`, nil) &&
			r.stream("text", say(
				"找到 3 个未完成的工单：\n\n| 工单 | 标题 | 状态 |\n|---|---|---|\n| DEMO-128 | 登录页在代理后超时 | 进行中 |\n| DEMO-131 | 夜间导出漏掉最后一小时 | 待办 |\n| DEMO-140 | 升级构建镜像 | 评审中 |\n\n要我先看哪一个？\n",
				"找到 3 張未完成的工單：\n\n| 工單 | 標題 | 狀態 |\n|---|---|---|\n| DEMO-128 | 登入頁在代理之後逾時 | 進行中 |\n| DEMO-131 | 夜間匯出漏掉最後一小時 | 待辦 |\n| DEMO-140 | 升級建置映像 | 審閱中 |\n\n要我先看哪一張？\n",
				"Three tickets are still open:\n\n| Ticket | Summary | Status |\n|---|---|---|\n| DEMO-128 | Login page times out behind the proxy | In Progress |\n| DEMO-131 | Nightly export misses the last hour | To Do |\n| DEMO-140 | Upgrade the build image | In Review |\n\nWhich one should I look at first?\n"))

	default:
		topic := short(text, 60)
		_ = r.stream("reasoning", say("先看一下项目里有什么，再回答。", "先看看項目裏有甚麼，再回答。", "Look at what the project holds before answering.")) &&
			r.tool("bash", obj{"command": "ls -la", "description": "List the project folder"}, "ls -la",
				"total 24\ndrwxr-xr-x 5 agent agent 4096 Dec  3 09:12 .\n-rw-r--r-- 1 agent agent  812 Dec  3 09:10 README.md\ndrwxr-xr-x 3 agent agent 4096 Dec  3 09:10 src\n", nil) &&
			r.tool("read", obj{"filePath": "/workspace/README.md"}, "README.md", "# Demo project\n\nA small service used by the demo mode.\n", nil) &&
			r.stream("text", say(
				"这是演示模式的预设回答。你问的是：**"+topic+"**\n\n## 我做了什么\n\n- 列出了项目目录\n- 读了 `README.md`\n\n## 示例代码\n\n```go\nfunc Health(w http.ResponseWriter, r *http.Request) {\n\tw.WriteHeader(http.StatusOK)\n\tfmt.Fprintln(w, \"ok\")\n}\n```\n\n可以试试这些说法，看不同的界面效果：\n\n1. “帮我**提交**并推送” — 会弹出许可请求\n2. “查一下 **Jira** 工单” — 走 MCP 工具并返回表格\n3. “**模拟错误**” — 看出错时的提示\n4. “动手前先**问我**” — 助手会向你提问\n5. 输入 `/` — 选择技能\n",
				"這是示範模式的預設回答。你問的是：**"+topic+"**\n\n## 我做了甚麼\n\n- 列出了項目目錄\n- 讀了 `README.md`\n\n## 範例程式碼\n\n```go\nfunc Health(w http.ResponseWriter, r *http.Request) {\n\tw.WriteHeader(http.StatusOK)\n\tfmt.Fprintln(w, \"ok\")\n}\n```\n\n可以試試以下說法，看看介面的其他部分：\n\n1. 「幫我**提交**並推送」會彈出許可請求\n2. 「查一下 **Jira** 工單」會使用 MCP 工具並傳回表格\n3. 「**模擬錯誤**」可以看到出錯時的提示\n4. 「動手前先**問我**」助手會向你提問\n5. 輸入 `/` 選擇技能\n",
				"This is a scripted answer of the demo mode. You asked: **"+topic+"**\n\n## What I did\n\n- Listed the project folder\n- Read `README.md`\n\n## Sample code\n\n```go\nfunc Health(w http.ResponseWriter, r *http.Request) {\n\tw.WriteHeader(http.StatusOK)\n\tfmt.Fprintln(w, \"ok\")\n}\n```\n\nTry these to see other parts of the interface:\n\n1. \"**commit** and push this\" asks for permission\n2. \"look up the **Jira** tickets\" uses an MCP tool and answers with a table\n3. \"**simulate error**\" shows a failed turn\n4. \"**ask me** before you start\" has the assistant ask you a question\n5. Type `/` to pick a skill\n"))
	}
	return ""
}

// addressShape is how a web address begins; it ends at a space or at what
// closes a sentence in English or in Chinese.
var addressShape = regexp.MustCompile(`https?://[^\s，。、；）)"'<>]+`)

// webAddress is the first web address in a text, without the full stop or
// comma of the sentence it ends.
func webAddress(text string) string {
	return strings.TrimRight(addressShape.FindString(text), ".,;:!?")
}

// between is what text holds between the first open and the close after it.
func between(text, open, close string) string {
	_, rest, ok := strings.Cut(text, open)
	if !ok {
		return ""
	}
	inner, _, ok := strings.Cut(rest, close)
	if !ok {
		return ""
	}
	return inner
}

// firstListed is the first assistant efp assistant list names: the first line
// after its heading that is not indented.
func firstListed(listed string) string {
	_, rows, ok := strings.Cut(listed, "\n\n")
	if !ok {
		return ""
	}
	for _, line := range strings.Split(rows, "\n") {
		if line != "" && !strings.HasPrefix(line, " ") {
			if fields := strings.Fields(line); len(fields) > 0 {
				return fields[0]
			}
		}
	}
	return ""
}
