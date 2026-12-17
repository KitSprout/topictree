# 參與 TopicTree

[English](CONTRIBUTING.md) | **繁體中文**

如何對 `topictree` 程式和它的文件提出修改，以及一個 pull request 在合併前要具備什麼。repository 的結構、建置、測試和發布方式寫在 [docs/development.zh-TW.md](docs/development.zh-TW.md)；本文只引用，不重複。

## 開始之前

- **一個 pull request 只做一件事。** 修正、功能或文件修改，各自開一個分支，對 `main` 發 pull request。較大的功能可以先把幾個 pull request 集中在整合分支（`feat/<name>`），完成並審查後再進 `main`。由擁有者審查和合併；合併本身不會發布任何東西。
- **先開 issue**：新增指令、選項、設定鍵或改變行為時，先在 issue 談定形式再寫程式。回報錯誤時寫明 `topictree version`、作業系統、執行的指令、它印出什麼、預期是什麼，以及能重現問題的最小資料庫（只用虛構內容，見[隱私與安全](#隱私與安全)）。
- **通用，而不是某個資料庫的需求。** 功能以「資料庫普遍是否需要」來判斷。某個資料庫的需求若能用它自己的設定、檔案或 skill 滿足，就用那個方式。
- **一件事只有一種說法。** 新選項不為已有寫法的事再加第二種拼法；拒絕訊息要指出可行的寫法。

## 進行修改

1. **先寫案例。** 寫出能呈現這個修改的案例（`tests/cases/<name>/`，格式見 `tests/cases.sh` 開頭的說明；單一指令無法呈現時用情境案例）或單元測試，先確認它在目前的程式上會失敗。案例用平白的英文描述它呈現什麼來命名（`setup-claude-keeps-local-skill-files`）。
2. **修改 `go/` 裡的程式。** 只改需要改的部分：不做這個修改用不到的重構或新套件。
3. **建置**測試要跑的執行檔（`sh go/build.sh bin`）。案例測試主腳本會把過期的原始碼校驗和記為測試失敗，並繼續執行。
4. **在同一個 pull request 更新修改所波及的地方**（見下方）。
5. **執行檢查**（見下方），並在 pull request 裡寫明跑了哪些。

### 修改還會波及什麼

依照[變更要一併更新的地方](docs/development.zh-TW.md#變更要一併更新的地方)的表格完成同一個 pull request 應包含的所有更新，包括 CLI 變更時搜尋舊寫法。

### 文件

- **以英文為準，繁體中文跟著英文。** `README`、`docs/guide`、`docs/how-to`、`docs/development`、`template/README` 和本文件旁邊都有 `.zh-TW.md`。改其中一個時，同一個 pull request 也要在同樣的位置改另一個，指令、選項和路徑都一致。不會寫中文的話，改英文檔並在 pull request 裡註明，由擁有者在合併前補上翻譯。
- **公開文件只描述目前的狀態。** 不寫「新增於」、不寫歷史、不寫計畫。README 不寫版本號。
- **名稱。** 「TopicTree」是產品名，`topictree` 是指令；指令、選項、鍵和路徑用程式碼格式，不翻譯。
- `TestHelpComplete` 檢查說明表是否有指令條目，以及有限的原始碼掃描找到的選項在說明中是否附有解釋。部分選項有例外。`TestDocsNameKnownCommands` 檢查行內程式碼及程式碼區塊中 `topictree` 後的第一個指令詞，也會在一般文字中查找特定的停用寫法。它會掃描根目錄的 README，以及 `docs/`、`template/`、`template/docs/`、`go/assistant/core/` 和 `go/assistant/templates/` 裡的 Markdown 檔案。請自行檢查子指令和選項，包括兩份貢獻指南及 PR 範本中的範例。

### Commit 與 pull request

- commit 訊息和 pull request 的文字用平白的英文描述行為：改了什麼、為什麼，讓只看 repository 的人看得懂。不提及私人筆記、內部討論編號、審查代號、人名或機器名稱。
- pull request 要列出跑過的檢查、結果、更新的文件，以及更新表中需要寫入 Release 說明的操作。移除或替換 Claude 權限時，請列出確切的清理步驟和保留舊項目時進行的升級測試結果。
- 功能類的 pull request 不改 `go/main.go` 的版本號；由發布用的 pull request 改（見[發布](docs/development.zh-TW.md#發布)）。
- **AI 協助的內容。** 若修改是由 AI 助手撰寫或大幅參與，pull request 說明的最後一行寫 `🤖 Written by an AI assistant (<tool>).` 或 `🤖 Written with an AI assistant (<tool>).`。開 pull request 的人要讀過、跑過其中的內容，並為它負責。

## 發 pull request 前的檢查

以 `main` 或整合分支（`feat/<name>`）為目標分支的 pull request，以及推送到 `main` 時，GitHub Actions 會在 Ubuntu 上執行 vet、啟用競態偵測的單元測試、再加上 `upgradetest` tag 執行一次同樣的測試（升級測試的 hook）、案例測試主腳本的自我檢查和全部八組案例測試，在 Windows 上執行 vet 和所有單元測試（檢查 POSIX 專屬行為的測試會在該處跳過）。分組測試失敗時，執行資料夾會附在該次 workflow 的執行結果中。govulncheck 在同樣的時機、每週一和手動觸發時檢查 Go 模組和標準函式庫。macOS 上的測試只在合併到 `main` 後和手動觸發時執行。

在 repository 根目錄、執行 `sh go/build.sh bin` 之後：

| 檢查 | 指令 |
|---|---|
| vet 與單元測試 | `(cd go && go vet ./... && go test -race ./...)` |
| 升級測試，當變更涉及 `go/upgrade*.go` 或 `go/internal/upgrade` 時 | `(cd go && go vet -tags upgradetest ./... && go test -race -tags upgradetest ./...)` |
| surface 清單是最新的 | `(cd go && go test -run TestSurface .)`（依上述說明更新之後） |
| 案例（建置產品頁需要 Python 3） | `sh tests/cases.sh -j 4`（全部案例，開發中可依名稱執行受影響的案例） |
| 改到 `tests/cases.sh` 或 `tests/scenario-lib.sh` 時，案例測試主腳本本身 | `sh tests/cases-selftest.sh`，也在 `TSH=dash` 和 `TSH="bash --posix"` 下執行 |
| 產品頁變更時 | `python3 -B -m unittest discover -s site`，再建置（見 `site/README.md`）並打開兩個語言的頁面 |
| 改到 shell 腳本時，換一個 shell | 用 `TSH=dash sh tests/cases.sh` 測試啟動程式和安裝腳本（`tt71-install-sh`） |
| 改到 shell 腳本時，每一種 Linux shell（需要 docker） | `sh tests/matrix.sh`（單元測試跑一次；案例在 dash、bash、`bash --posix` 和 busybox sh 下執行啟動程式和安裝腳本，案例測試主腳本的自我檢查則在這些 shell 下執行主腳本和啟動程式） |
| 沒有多餘空白 | `git diff --check origin/main...` |

測試主腳本有變更時，直接用另一種 shell 執行（`dash tests/cases.sh`）。案例輔助腳本有變更時，用同一種 shell 搭配該腳本平時收到的引數直接執行。`TSH` 選擇執行啟動程式和安裝腳本的 shell。案例測試主腳本用 `sh` 執行輔助腳本與平行執行程式。

修改本來就要改變許多案例的輸出時，`UPDATE=1 sh tests/cases.sh [<case>…]` 會把新的輸出寫進它們的預期檔案；變更的結束碼、失敗的 `after` 腳本、真實路徑，以及每次執行都不同的輸出，它都拒絕寫入；對情境案例，它只在 `scenario.out` 新增 id，絕不刪除（細節見 `docs/development.zh-TW.md`）。要在乾淨的工作目錄上執行，絕不用來掩蓋還沒弄清楚原因的失敗。用 `git diff -U0 tests/cases | grep '^[-+][^-+]' | sort | uniq -c | sort -rn` 檢查差異，它把相同的變更行分組，讓例外的變更顯露出來，最後交給 CI 確認。

跑完所有案例需要一段時間。開發時跑受影響的案例，發 pull request 前跑一次全部案例。擁有者在發布前也會執行 `sh tests/matrix.sh`。

## 隱私與安全

這個 repository 是公開的。每次推送前，逐一檢查會公開的 commit，包括差異、完整訊息，以及作者與提交者的姓名和電子郵件地址。

- **不含個人資料**：姓名、電子郵件（測試用 `example.com` 或 `.invalid`）、電話、地址。
- **不含機密**：金鑰、token、密碼，即使已經撤銷。
- **不含私人細節**：主機名稱、機器識別碼、家目錄路徑（`/Users/<name>`、`/home/<name>`）、真實資料庫的內容。
- **測試資料庫用虛構內容。** 不要把真實資料庫的紀錄、頁面或清單複製進案例，縮減過也不行；改寫成能呈現同一件事的虛構內容。

若分支以 `origin/main` 為基礎，更新遠端參照後可用以下指令。依每個推送的參照會公開的內容調整範圍。

```
git fetch origin
git log --format=fuller --no-mailmap --patch --diff-merges=separate --root origin/main..HEAD
```

TopicTree 本身的安全問題（繞過拒收的方法、外洩、權限給得太寬）請私下告知擁有者，不要開公開的 issue；做法見 [SECURITY.md](SECURITY.md)。
