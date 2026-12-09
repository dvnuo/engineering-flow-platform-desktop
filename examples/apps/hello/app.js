// Hello Spark: the three things an app of the base can do, in a page of its own.
(function () {
  "use strict";

  var words = {
    en: {
      title: "Hello Spark", intro: "This app runs in Spark on your computer. It reaches past this page only by asking Spark.",
      noteTitle: "A note it keeps", save: "Save", saved: "Saved.",
      noteName: "Title", noteKind: "Kind", kindTodo: "To do", kindIdea: "Idea", kindDone: "Done", noteKindHint: "Kept with the note.",
      noteText: "Note", notePinned: "Keep it on top",
      folderTitle: "A folder you give it", pick: "Pick a folder", write: "Write hello.txt there", empty: "Nothing in it yet.",
      noFolder: "No folder yet", folder: "Folder", fileName: "Name", fileSize: "Size",
      jiraTitle: "A Jira issue, looked up as you", issueKey: "Issue key", lookup: "Look it up",
    },
    "zh-Hans": {
      title: "你好，Spark", intro: "这个应用在你电脑上的 Spark 中运行，只能通过 Spark 访问页面以外的东西。",
      noteTitle: "它保存的一条笔记", save: "保存", saved: "已保存。",
      noteName: "标题", noteKind: "类别", kindTodo: "待办", kindIdea: "想法", kindDone: "已完成", noteKindHint: "和笔记一起保存。",
      noteText: "笔记", notePinned: "置顶",
      folderTitle: "你交给它的文件夹", pick: "选择文件夹", write: "在那里写入 hello.txt", empty: "里面还没有东西。",
      noFolder: "还没有文件夹", folder: "文件夹", fileName: "名称", fileSize: "大小",
      jiraTitle: "以你的身份查一个 Jira 工单", issueKey: "工单编号", lookup: "查询",
    },
    "zh-Hant-HK": {
      title: "你好，Spark", intro: "這個應用程式在你電腦上的 Spark 中運行，只能透過 Spark 存取頁面以外的東西。",
      noteTitle: "它儲存的一則筆記", save: "儲存", saved: "已儲存。",
      noteName: "標題", noteKind: "類別", kindTodo: "待辦", kindIdea: "想法", kindDone: "已完成", noteKindHint: "和筆記一起儲存。",
      noteText: "筆記", notePinned: "置頂",
      folderTitle: "你交給它的資料夾", pick: "選擇資料夾", write: "在那裏寫入 hello.txt", empty: "裏面還沒有東西。",
      noFolder: "還沒有資料夾", folder: "資料夾", fileName: "名稱", fileSize: "大小",
      jiraTitle: "以你的身份查一張 Jira 工單", issueKey: "工單編號", lookup: "查詢",
    },
  };
  var lang = "en";
  function w(key) { return (words[lang] || words.en)[key] || words.en[key]; }
  function translate(context) {
    lang = words[context.language] ? context.language : "en";
    document.querySelectorAll("[data-text]").forEach(function (el) { el.textContent = w(el.getAttribute("data-text")); });
    // A control with no words of its own beside it is named for a screen reader, and for efp app page.
    document.querySelectorAll("[data-label]").forEach(function (el) { el.setAttribute("aria-label", w(el.getAttribute("data-label"))); });
    document.title = w("title");
  }

  var $ = function (id) { return document.getElementById(id); };
  function problem(err) {
    $("problem").hidden = !err;
    $("problem").textContent = err ? String(err.message || err) : "";
  }

  async function showFolders(selected) {
    var folders = await spark.files.folders();
    var select = $("folders");
    select.innerHTML = "";
    if (!folders.length) {
      select.add(new Option(w("noFolder"), ""));
    }
    folders.forEach(function (f) { select.add(new Option(f.name, f.id, false, f.id === selected)); });
    await showFiles();
  }

  async function showFiles() {
    var folder = $("folders").value;
    var list = $("files");
    var preview = $("preview");
    list.innerHTML = "";
    preview.innerHTML = "";
    list.closest(".files").hidden = !folder; // no heading over nothing
    if (!folder) return;
    var answer = await spark.files.list(folder, "");
    if (!answer.entries.length) {
      list.innerHTML = "<tr><td class='muted' colspan='2'></td></tr>";
      list.querySelector("td").textContent = w("empty");
    }
    for (var entry of answer.entries.slice(0, 200)) {
      var row = list.insertRow();
      row.insertCell().textContent = (entry.dir ? "📁 " : "") + entry.name;
      var size = row.insertCell();
      size.className = "fit faint";
      size.textContent = entry.dir ? "" : Math.ceil(entry.size / 1024) + " KB";
      if (!entry.dir && /\.(png|jpe?g|gif|webp)$/i.test(entry.name) && preview.childElementCount < 12) {
        var figure = document.createElement("figure");
        var img = document.createElement("img");
        img.alt = entry.name;
        img.src = await spark.files.url(folder, entry.name);
        var caption = document.createElement("figcaption");
        caption.textContent = entry.name;
        figure.append(img, caption);
        preview.appendChild(figure);
      }
    }
  }

  // A scheduled run: no one sees this page. It does the task, says how it
  // went, and asks the member nothing (Spark would refuse).
  async function runTask(task) {
    try {
      if (task.task !== "write-hello") throw new Error("Hello Spark has no task " + task.task);
      // The first folder the member gave the app, else the app's own.
      var folders = await spark.files.folders();
      var folder = folders.length ? folders[0] : { id: "app", name: "the app's own folder" };
      await spark.files.writeText(folder.id, "hello.txt", "Hello from a scheduled run at " + new Date().toISOString() + "\n");
      await spark.schedule.done("Wrote hello.txt in " + folder.name + ".");
    } catch (err) {
      await spark.schedule.fail(String(err.message || err));
    }
  }

  spark.onContext(translate);
  spark.ready.then(async function (info) {
    if (info.scheduled) return runTask(info.scheduled);
    translate(spark.context);
    var note = (await spark.storage.get("note")) || {};
    $("noteName").value = note.name || "";
    $("noteKind").value = note.kind || "todo";
    $("note").value = note.text || "";
    $("notePinned").checked = Boolean(note.pinned);
    if (info.permissions.indexOf("files") >= 0) {
      await showFolders();
    }
  }).catch(problem);

  $("save").onclick = function () {
    problem(null);
    var note = { name: $("noteName").value.trim(), kind: $("noteKind").value, text: $("note").value, pinned: $("notePinned").checked };
    spark.storage.set("note", note).then(function () { $("saved").textContent = w("saved"); }, problem);
  };
  $("pick").onclick = function () {
    problem(null);
    spark.files.pickFolder().then(function (folder) { if (folder) return showFolders(folder.id); }).catch(problem);
  };
  $("folders").onchange = function () { showFiles().catch(problem); };
  $("writeFile").onclick = function () {
    problem(null);
    var folder = $("folders").value;
    if (!folder) return;
    spark.files.writeText(folder, "hello.txt", "Hello from " + w("title") + " at " + new Date().toISOString() + "\n")
      .then(showFiles).catch(problem);
  };
  $("lookup").onclick = function () {
    problem(null);
    var key = $("issue").value.trim();
    if (!key) return;
    $("jira").hidden = false;
    $("jira").textContent = "…";
    spark.connector.run("jira", ["issue", "view", key, "--json"]).then(function (answer) {
      $("jira").textContent = answer.exit === 0 ? answer.out : (answer.err || answer.out || "exit " + answer.exit);
    }, function (err) {
      $("jira").hidden = true;
      problem(err);
    });
  };
})();
