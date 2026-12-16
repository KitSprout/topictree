<div align="center">

<img alt="TopicTree" src="docs/assets/topictree-logo-light.svg#gh-light-mode-only" width="420">
<img alt="TopicTree" src="docs/assets/topictree-logo-dark.svg#gh-dark-mode-only" width="420">

<br><br>

[![Release](https://img.shields.io/github/v/release/KitSprout/topictree?label=release)](https://github.com/KitSprout/topictree/releases/latest)
[![License: MIT](https://img.shields.io/github/license/KitSprout/topictree?label=license)](LICENSE)
[![Platforms](https://img.shields.io/badge/platforms-Linux%20%7C%20macOS%20%7C%20Windows-4D8A1F)](#安裝)
[![Claude Code](https://img.shields.io/badge/Claude%20Code-skill-183E34)](#搭配-claude-code)

[English](README.md) | **繁體中文**

</div>

本頁是英文 README 的翻譯，兩者不一致時以英文版為準。

**TopicTree** 是 AI 助手存放紀錄的地方：一個命令列工具，把決定、筆記和任務以 Markdown 存在你自己的 git repo 裡，你用的每台機器共用同一份。

它把你做的決定、還沒做完的事和學到的東西依主題整理，格式由各個資料庫自己設定，每次寫入在 commit 前都會檢查。你用的每台機器，以及機器上的每個助手 session，都透過同一個指令 `topictree` 讀寫這些檔案；所以今天在一台機器上做的決定，下個月在另一台機器上還找得到，連同當時的理由。

<p align="center">
  🌐 <a href="https://kitsprout.github.io/topictree/zh-TW/">網站</a> ·
  🚀 <a href="#快速開始">快速開始</a> ·
  📦 <a href="https://github.com/KitSprout/topictree/releases/latest">下載</a> ·
  📖 <a href="docs/guide.zh-TW.md">使用指南</a> ·
  🧭 <a href="docs/how-to.zh-TW.md">操作範例</a> ·
  🗂️ <a href="template/README.zh-TW.md">資料格式</a> ·
  🛠️ <a href="docs/development.zh-TW.md">開發</a>
</p>

## 運作方式

- **資料庫（store）** 不是資料庫軟體，而是一個 git repo，也就是資料 repo，存放筆記、決定、任務和頁面。
- **資料庫資料夾（store folder）** 是機器上的 clone。每台機器用 `topictree init` 建立一次，之後所有指令都在這裡運作。
- **每次寫入** 都會新增或修改資料庫資料夾裡的檔案，經過檢查後 commit 和 push。讀取時，如果上次 fetch 已超過一分鐘，會先 fetch。

## 特色

- **你的檔案，你的 repo。** 筆記、決定、任務和主題頁都是一般的 Markdown，放在你自己託管的 git repo 裡；只用 git 和文字編輯器就能讀（見[資料格式](template/README.zh-TW.md)）。
- **每次寫入都會檢查。** commit 之前，TopicTree 會依資料庫的格式和規則檢查，並拒收金鑰、token 和密碼（資料庫開啟這項設定時，個人資料也會拒收）；被拒絕的寫入什麼都不會 commit。資料庫的 git hook 會讓手動做的 commit 也通過同樣的檢查。
- **重要的變更由你確認。** 主題樹新增的頂層值、清單或設定的任何修改，以及預設情況下的刪除、改名或搬移，都會先成為提案，等你確認。
- **一個資料庫，多台機器。** 每次寫入都會馬上 commit 和 push。兩台機器的寫入會在不改寫已 push 的 commit、也不強制 push 的前提下合併；真正的衝突會停下來等待，不會自行猜測。
- **以主題整理。** `topictree now <topic>` 一次列出主題目前有效的決定、未完成的任務和主題頁；`find` 用來搜尋，`log` 列出歷史。
- **為助手設計，沒有助手也能用。** 在任何 shell 都能執行；`topictree setup claude` 會為 Claude Code 安裝 skill 和使用它所需的權限項目。

## 它不是什麼

- **不是 app，也不是服務。** 沒有視窗、伺服器，也不用另外註冊帳號：只有一個支援 Linux、macOS 和 Windows 的程式，加上你已經在用的 git 主機。
- **不是 AI 模型，也不是 agent。** 它不呼叫任何模型，兩次指令之間也沒有任何東西在背景運作；寫入的是你已經在用的助手。
- **不是通用的 git 用戶端。** 它只在 `topictree init` 設定過的資料夾裡運作，不會改動其他任何 repo。

## 為什麼不用 CLAUDE.md，或直接把 Markdown 放進 git？

- **CLAUDE.md 和自動記憶（auto memory）。** Claude Code 每個 session 開始時都會載入 CLAUDE.md，內容是你寫給助手的指示，所以最好保持簡短；自動記憶是 Claude 自己記下的筆記，只存在一台機器上。它們適合放「怎麼做事」。TopicTree 存的是紀錄本身：每個決定、筆記和任務各是一個檔案，放在每台機器共用的 repo 裡，session 需要時才依主題讀取；決定會留下它依據的原話，以及它推翻了什麼。兩者可以並用：`topictree setup claude` 只加上 skill 和權限項目，不會動你的 CLAUDE.md。
- **直接把 Markdown 放進 git。** 資料庫就是這樣的 repo，只用 git 和編輯器也能讀寫。TopicTree 多的是格式和一個指令：紀錄依日期和主題歸檔，任務有狀態，欄位和清單由資料庫自己定義；`topictree now <topic>` 一次列出主題目前有效的決定和未完成的任務；每次寫入都經過檢查、commit 和 push，多台機器的寫入會合併，真正的衝突會停下來等你。少了它，每個助手 session 都得先被告知這套格式，並自己遵守。
- **什麼時候用不到它：** 只有一台機器、一個專案和幾則筆記時，自動記憶或專案裡的一個筆記檔就夠了。

## 安裝

每台機器需要 git 2.38 或更新版本，以及 POSIX shell（Windows 上用 Git for Windows 的 Git Bash）。

Windows 只有部分支援。單元測試在 CI 的 Windows 上執行，`topictree upgrade` 在 Windows 上盡力而為。終端機版面、`chat` 的 Ctrl-C、短指令的更新，以及採用你指定的除錯紀錄檔（`TOPICTREE_DEBUG=<檔案>`）的條件，還沒有在 Windows 機器上手動檢查過。

**一條指令。** 下載這個系統用的程式和 Release 的 `SHA256SUMS`，校驗檔案後放進 `~/.local/bin`（`--dir <資料夾>` 指定其他資料夾，`--version <標籤>` 指定其他 Release）。需要 `curl` 或可限定只用 HTTPS 的 `wget`（GNU wget），以及 `sha256sum` 或 `shasum`；下載一律從 HTTPS 與 TLS 1.2 以上開始；curl 的轉址也只走 HTTPS（wget 會依伺服器的轉址走）；替換執行檔後，如果已設定資料庫和 Claude Code，會嘗試更新個人 skill；沒有 Claude Code 時會說明並略過這一步。之後要更新時，執行 `topictree upgrade`（再執行一次安裝程式也可以）；請看[升級](docs/guide.zh-TW.md#升級)。[離線安裝](docs/guide.zh-TW.md#離線安裝)

```
curl -fsSL https://kitsprout.github.io/topictree/install.sh | sh
```

選項放在 `sh -s --` 後面，例如 `… | sh -s -- --dir /usr/local/bin`；也可以用 `TOPICTREE_INSTALL_DIR` 指定資料夾。執行 `which -a topictree` 可依搜尋順序列出 PATH 上的所有副本。

<details>
<summary><b>手動安裝</b>：從 Releases 下載你的系統用的檔案</summary>

從 [Releases](https://github.com/KitSprout/topictree/releases) 下載你的系統用的檔案和 `SHA256SUMS`：

| 系統 | 檔案 |
|---|---|
| Linux，x86-64 | `topictree-linux-amd64` |
| Linux，ARM64 | `topictree-linux-arm64` |
| macOS，Apple 晶片 | `topictree-darwin-arm64` |
| macOS，Intel | `topictree-darwin-amd64` |
| Windows，x86-64 | `topictree-windows-amd64.exe` |

```
curl -fsSLO https://github.com/KitSprout/topictree/releases/latest/download/topictree-linux-amd64
curl -fsSLO https://github.com/KitSprout/topictree/releases/latest/download/SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS
install -m 755 topictree-linux-amd64 ~/.local/bin/topictree
```

在 macOS 上用 `shasum -a 256 <檔案>` 校驗，在 Windows 上用 `certutil -hashfile <檔案> SHA256`。把檔案命名為 `topictree`（Windows 上是 `topictree.exe`），放進 PATH 裡的資料夾。更新時執行 `topictree upgrade`，或換掉檔案。

</details>

## 快速開始

**1. 資料庫的 repo。** 在 GitHub、GitLab 或任何 git 主機上建一個 repo，並把本 repo [`template/`](template/) 資料夾裡的檔案 commit 進去。資料庫 README 說明格式，並在 Procedures 一節連結到維護程序。TopicTree 的訊息會指向這一節。下面那一次 `git commit` 是你自己做的：如果這台機器上 `git config user.email` 什麼都沒印出來，先設定身分（`git config --global user.name 'Your Name'` 和 `git config --global user.email you@example.com`，換成你自己的值）。

```
git clone git@github.com:you/notes.git /tmp/notes-seed
cp -R <this repository>/template/. /tmp/notes-seed/      # 資料庫 README 和它的繁體中文翻譯、它連結的程序和 .gitattributes
git -C /tmp/notes-seed add -A
git -C /tmp/notes-seed commit -m 'The store format files'
git -C /tmp/notes-seed push
```

**2. 每台機器上的資料庫資料夾。** `init` 會 clone 那個 repo，所以機器需要能存取它的 git 登入；在 GitHub 上，之後可以用 `topictree setup key` 給資料庫資料夾一把專屬的 deploy key。資料夾要放在沒有助手 session 會從那裡開始的地方：放在你的專案資料夾旁邊，不要放在專案資料夾裡，也不要直接用家目錄（session 的工作目錄和它重疊時，TopicTree 會警告）。

新 clone 從第一次 checkout 就使用 `core.autocrlf=false` 和 `core.eol=lf`，以保留 LF 換行。Git 仍會遵循個別路徑的 `eol` 屬性。

```
# 第一台機器：新的資料庫還需要 --owner，也就是你自己 git commit 用的 e-mail；
# --name 為它取名稱
topictree init --host laptop --remote git@github.com:you/notes.git --branch main \
  --name notes --owner you@example.com

# 其他每台機器：一樣的指令，不加 --name 和 --owner，換成自己的 --host
topictree init --host desktop --remote git@github.com:you/notes.git --branch main
```

不加 `--dir` 時，這台機器還沒存過的 `--remote`，在沒有選資料庫時，會 clone 到 `~/topictree/<name>`（Windows 是 `%USERPROFILE%\topictree\<name>`），名稱取自資料庫 `topictree.yaml` 裡的 `name:`（沒有名稱的資料庫，資料夾是 `main`）；沒有 `--remote`、`--remote` 是已存資料庫的 remote，或已經選了資料庫（`--store` 或 `TT_STORE_DIR`）時，`init` 作用在所選或相符的已存資料庫上；`--dir <absolute path>` 則把資料庫資料夾放到別處。資料庫應該放在專屬的上層資料夾裡，例如 `~/topictree`：TopicTree 會在資料庫資料夾旁邊放兩個資料夾，`<store folder>.key`（它的金鑰）和 `<store folder>.worktrees`（它的 worktree），專屬的上層資料夾讓這三者放在一起，遠離你的專案，也遠離任何助手 session 的工作目錄。

一台機器可以放好幾個資料庫（例如一個個人資料庫和一個家庭資料庫）：每個資料庫在自己的 `topictree.yaml` 裡用 `name:` 為自己取名稱，`init` 依這個名稱存下每個資料夾，`init --primary` 選出沒有指名資料庫的指令所用的資料庫，在指令名稱之後加 `--store <name>` 則選另一個（[使用指南](docs/guide.zh-TW.md#一台機器上的多個資料庫)）。

**3. 寫入和讀取。** 文字從 stdin 輸入。可以接收文字的指令，在 stdin 不是終端機時會讀取輸入，所以在腳本或助手的 shell 裡，要給它 heredoc 或 `</dev/null`。

```
# 主題是資料庫主題樹裡的值，主題樹的頂層是 `area`。
# 新增頂層值會成為提案：它以 1 結束、什麼都不寫，並列出這項變更
# 和加入它的 `topictree confirm …` 指令；執行那個指令。
echo 'The UPS and its shutdown rules.' | topictree value add area ups

topictree add note --topic ups <<'EOF'
Replaced the UPS battery; the runtime test passed.
EOF
topictree add task --title 'Check the UPS runtime again' --topic ups </dev/null

topictree now ups      # 目前有效的決定、未完成的任務和主題頁
topictree log ups      # 這個主題的筆記和任務紀錄
```

- **結束代碼：** 0 完成並已 push；1 被拒絕或成為提案，什麼都沒寫；3 已寫在本機但還沒 push：不要重複執行，下一次寫入或 `topictree sync` 會把它 push 出去。
- **等待中的事項：** `topictree status` 在資料庫資訊之後列出待處理的事項，沒有待辦事項時會印出 `Nothing waits:`。`topictree now` 列出所有未完成的任務。
- **決定** 會附上它所依據的原話：內文最後要有 `## Words`、`## Premises` 和 `## Overrides`（見 `topictree help add decision`）。
- **說明：** `topictree help` 依類別列出內建指令，並附上所選資料庫的自訂指令摘要。`topictree help <command>` 顯示完整寫法、選項和範例。用 `topictree help options` 查看通用選項和環境變數。助手和排程 job 會先提出這台機器尚未確認的資料庫指令版本，除非設定檔裡該資料庫的區段寫著 `confirm_commands = off`（只對 `topictree init` 設定的資料庫資料夾有效）。[使用指南](docs/guide.zh-TW.md)涵蓋任務狀態、主題頁、同步和衝突，以及各項檢查。[資料格式](template/README.zh-TW.md)說明每一種紀錄。

## 搭配 Claude Code

`init` 之後執行一次（在終端機裡，`init` 會主動詢問要不要設定；Claude Code 的設定資料夾必須已經存在，所以要先啟動過一次 Claude Code）：

```
topictree setup claude
```

它會將個人 skill 安裝到 `~/.claude/skills/`（有設定 `CLAUDE_CONFIG_DIR` 時寫在那裡），並在備份既有檔案後，把 TopicTree 的權限項目加進 Claude Code 的 `settings.json`；它會印出加入了什麼，以及如何還原。新增或搬移資料庫時，或 `topictree status` 提示 skill 過期、安裝程式提示需要更新權限時，請再執行一次。不需要安裝 plugin。助手 session 做的寫入會標上那個 session。

其中一個項目，是讓 Claude Code 的檔案編輯工具在修改你的本機 `commands.yaml` 前先詢問。更新後如果新增了項目，請再執行一次 `topictree setup claude`；Release 說明會指出是哪些更新。

## 文件

- [使用指南](docs/guide.zh-TW.md)：設定機器、每個指令、任務、確認、同步、檢查，以及 TopicTree 保證什麼。
- [操作範例](docs/how-to.zh-TW.md)：常見工作的簡短做法：建立資料庫、加入機器、搭配助手使用、確認提案、升級，以及停止之後的復原。
- [資料格式](template/README.zh-TW.md)：資料庫的結構、它的紀錄（決定、筆記等）的寫法，以及如何手動讀寫資料庫。每個資料庫都會保留一份（見快速開始第 1 步）。
- [開發](docs/development.zh-TW.md)：建置、測試與發布。
- [參與貢獻](CONTRIBUTING.zh-TW.md)：如何提出變更，以及發 pull request 前的檢查。
- [安全政策（英文）](SECURITY.md)：哪些版本會收到修正，以及如何私下回報安全漏洞。

## 授權

MIT；見 [LICENSE](LICENSE)。
