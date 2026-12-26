# TopicTree 資料庫

[English](README.md) | **繁體中文**

這個 repo 是一個 [TopicTree](https://github.com/KitSprout/topictree) 資料庫：用一般的 Markdown 存放決定、筆記、任務和主題頁，每台保有副本的機器共用。

本頁屬於資料庫的擁有者：在這裡寫這個資料庫放什麼、讀者該知道什麼，用哪種語言都可以；不需要的那個語言版本可以刪掉。TopicTree 更新時不會替換本頁。請保留最後兩節，因為 TopicTree 的訊息會提到它們。

## 什麼放在哪裡

| 要找 | 看這裡 |
|---|---|
| 主題現在的狀況 | `pages/` |
| 還沒做完的事 | `tasks/` |
| 決定和筆記，依日期 | `records/` |
| 主題和欄位可以用的值 | `lists/` |
| 資料庫的設定 | `topictree.yaml` |

## 格式（Format）

[docs/topictree-format.zh-TW.md](docs/topictree-format.zh-TW.md) 說明各種檔案，以及沒有 TopicTree 時如何讀寫。TopicTree 的訊息會提到下面三節，完整內容都在那份說明裡。

### 手動寫入（Writing by hand）

[docs/topictree-format.zh-TW.md 的「手動寫入」](docs/topictree-format.zh-TW.md#手動寫入writing-by-hand)：紀錄、頁面、主題和更正的寫法，以及 commit 前要檢查什麼。

### Commit 訊息（Commit messages）

[docs/topictree-format.zh-TW.md 的「Commit 訊息」](docs/topictree-format.zh-TW.md#commit-訊息commit-messages)：每種 commit 的寫法。

### 機器的 TopicTree 資料夾該放哪裡（Where a machine's TopicTree folder goes）

[docs/topictree-format.zh-TW.md 的「機器的 TopicTree 資料夾該放哪裡」](docs/topictree-format.zh-TW.md#機器的-topictree-資料夾該放哪裡where-a-machines-topictree-folder-goes)：放在 session 啟動所在的資料夾旁邊，絕不放在裡面。

## 程序（Procedures）

[docs/procedures.md](docs/procedures.md) 有這些事的步驟：從歷史中移除外洩資料、修復 CRLF 換行的簽出、在分支改寫後重設資料庫資料夾、切斷一台機器的存取，以及移除測試紀錄。
