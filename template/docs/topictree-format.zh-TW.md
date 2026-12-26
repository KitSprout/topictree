# TopicTree 資料庫格式

[English](topictree-format.md) | **繁體中文**

本頁是英文版的翻譯，兩者不一致時以英文版為準。

這是 TopicTree 對資料庫格式 3 的說明，內容以 TopicTree 0.15.0 為準。有新版時整份替換；這個資料庫與此不同的做法寫在它的 README。

這個 repo 是一個 TopicTree 資料庫，格式為 3：存放使用者的決定、筆記、任務和頁面，每台保有副本的機器共用。在每台使用它的機器上，資料庫資料夾就是那台機器的 TopicTree 資料夾，`topictree` 讀寫這個資料夾，每次寫入都先檢查，再 commit 並 push 到設定的分支。本頁說明格式，讓資料庫在沒有 TopicTree 時仍然讀得懂、寫得了。

設定的分支是每台機器的資料庫資料夾寫入的分支。在有 TopicTree 的機器上，`git -C <store folder> config topictree.branch` 會印出它。

## 結構

最上層資料夾的 `topictree.yaml` 放資料庫的設定（見下面的「設定」）。它的 `paths` 各項為每個資料夾指定種類；新的資料庫有四個：

- `records/`（種類 `record`）：`records/<yyyy>-<mm>/<dd>/<id>.md`，每筆紀錄一個檔，只能新增：後來的紀錄修正先前的紀錄（見「紀錄」）。
- `pages/`（種類 `page`）：每個主題最多一個主題頁，只記錄現在的狀況（見「主題頁」）。
- `lists/`（種類 `list`）：主題樹的封閉值，以及每個清單欄位的值（見「主題樹與清單」）。
- `tasks/`（種類 `task`）：每個任務一個任務頁，有它的狀態和條目；任務種類宣告了核取方塊段落時，頁面上也有核取方塊（見「任務頁」）。

資料庫可以加入自己的頁面種類的資料夾（每日頁、裝置頁；見「宣告種類的頁面」）、一般檔案的資料夾（種類 `asset`），以及 TopicTree 從不讀取的資料夾（種類 `excluded`）。沒有任何一項涵蓋到的東西（README、`docs/`、筆記應用程式自己的資料夾）都屬於資料庫自己：TopicTree 不檢查它們的內容。

時間是資料庫時區（設定裡的 `timezone`）的當地時間，不寫位移。

## 設定

`topictree.yaml` 是 YAML。沒寫的鍵採用預設值；不認得的鍵是問題，絕不會被默默忽略。在有 TopicTree 的機器上，`topictree settings` 印出資料庫宣告的內容，以及每個資料夾的規則從哪裡來，`topictree check` 列出設定的問題。

| 鍵 | 內容 | 沒寫時 |
|---|---|---|
| `format` | `3`：本頁說明的格式 | 必填：沒有 `format: 3` 的檔案不會被讀取 |
| `owners` | 手動 commit 到資料庫的人所用的 commit e-mail 地址；不可使用網域 `assistant.topictree.invalid` 的地址，那是助手 commit 所用的網域 | 必填 |
| `timezone` | IANA 時區名稱 | 這台機器的時區；`topictree init` 會寫入 |
| `language` | 資料庫的內文所用的語言，例如 `en` 或 `zh-Hant` | `en` |
| `about` | 這個資料庫的用途，以及什麼不放進來：最多 20 行文字的清單，每行最多 300 個字元，`topictree settings` 最先印出它 | 什麼都不印 |
| `name` | 資料庫的名稱，每台機器都相同，給放了好幾個資料庫的機器用：小寫字母、數字和連字號，以字母開頭，最長 30 個字元（`--store <name>` 指名資料庫） | 資料庫沒有名稱：一台機器只放它一個 |
| `rules` | 資料庫裡一個檔案的路徑，放資料庫給助手的規則（最多約 200 行），`topictree rules` 會印出它；變更這個檔案需要使用者確認，和變更設定一樣 | 沒有規則檔 |
| `commands` | 相對於資料庫根目錄的可見路徑，位於排除路徑和紀錄資料夾之外，指向一個最大 256 KiB 的一般 YAML 檔 | 資料庫根目錄的 `commands.yaml`（如果有的話） |
| `skills` | 資料庫裡一個資料夾的路徑（相對路徑，不含 `..`，也不是 `.git` 或 `topictree.yaml`），放資料庫自己的政策檔、`description.md` 和額外的 skill，由 `topictree setup claude` 安裝到 Claude Code | `skills/` |
| `skill` | `shared` 或 `own`：`own` 會整個安裝資料庫的 skill 資料夾（其中的 `SKILL.md` 和旁邊的檔案），但不含 `base/` 資料夾和規則檔，取代 TopicTree 替這個資料庫組出來的 skill | `shared` |
| `reminders` | `topic_page`：`true` 或 `false`；`false` 會省略寫入紀錄後印出的提醒（該主題有頁面，可以 check in） | `true` |
| `remove_records` | `true` 讓 `topictree repair <id> --remove` 可以移除一筆有效的紀錄（例如歸檔到錯誤資料庫的那一筆），以使用者確認的提案進行；git 的歷史會留著它 | `false`：沒有任何 TopicTree 指令會移除有效的紀錄 |
| `paths` | 每個資料夾（以 `/` 結尾）或檔案：`kind`（`record`、`page`、`list`、`task`、`asset`、`excluded`，或 `kinds` 底下的頁面種類）、`write`（`edit`、`append`、`add-only`、`frozen`）和 `route`（`main`、`ask`、`pr`、`refused`）；較深的一項沒寫的部分取自它上一層的那一項 | 無：`topictree init` 寫入上面那四項 |
| `tree` | `levels`：主題樹最上面的封閉層級，最上層在前 | `levels: [area]` |
| `detail` | `true` 開啟 `detail` 鍵，給主題樹有細節層級的資料庫用 | `false` |
| `fields` | 資料庫自己的欄位：每個名稱有 `type`（`date`、`time`、`number`、`list`、`link`、`text`、`serial`）、`many`、`kinds`、`required`、`pending`、`min`、`max`、`list`（清單欄位讀取的清單檔：清單資料夾裡的檔名，例如 `list: owner.md`）、`series`（`serial` 欄位的系列：從每個系列的字母對應到 `open` 或 `closed` 的對照表，例如 `series: {Q: open}`；已關閉的系列不再給新的編號） | 無 |
| `kinds` | 頁面種類：每個名稱有 `path`、`kind_value`、`template`、`id`、`date`、`topic`、`entries`、`checkboxes`、`protected`；在 `task` 底下是任務種類自己的鍵，以及它的狀態欄位 `state` | 任務種類的預設值 |
| `kind_key` | 頁面不論放在哪裡，都由這個 frontmatter 鍵的值決定它的種類 | 頁面依它的種類所在的資料夾找到 |
| `states` | 任務狀態，依順序，各附類別（`open`、`closed-done`、`closed-cancelled`） | `todo`、`waiting`、`deferred`、`monitoring`（open）；`done`；`dropped` |
| `operations` | `delete`、`rename` 和 `move` 的路由 | `ask` |
| `default_route` | `paths` 沒有涵蓋的每個路徑的路由 | TopicTree 自己的資料夾走 `main` |
| `refuse` | `secrets`、`personal_data`：`true` 或 `false`；`allow`：逐一放行的內建種類，名稱依 TopicTree 的回報；`add`：資料庫在這之外另外拒收的內容：它自己的拒收規則（一個 `label` 和一個 `match`，Go 語法的正規表示式）、單獨一個內建種類的名稱（在它所屬的群組關閉時開啟它），或附上 `match`（取代那個種類的拒收規則） | `secrets: true`、`personal_data: false`；無；無 |
| `sync` | `merge` 或 `rebase` | `merge` |
| `author` | `name`、`email`：TopicTree 自己的 commit 的身分；e-mail 不可使用 `assistant.topictree.invalid` 網域 | `TopicTree <host> <<host>@topictree.invalid>` |
| `trailers` | `false` 省略 TopicTree 加在 commit 訊息末尾的那幾行 | `true` |
| `host` | `github` 或 `gitlab`：遠端所在的主機種類 | `github` |

變更這個檔案需要使用者確認（見「變更這個 repo」）。

資料庫指令檔把每個詞對應到一個定義，定義有一行 `about`，以及 `run` 和 `sh` 兩者中的一個，剛好一個。`run` 以字串的 YAML 清單給出一個程式和它的起始參數。`sh` 提供 POSIX shell 文字，參數以 `"$@"` 傳入。相對路徑的 `run` 程式從資料庫根目錄解析，即使 `commands:` 把檔案放在別的資料夾。把 `cwd` 設成相對於資料庫根目錄、已存在的一般目錄，就能改變子行程的工作目錄。使用者直接呼叫時，從磁碟讀取設定和定義。助手和 job 從同一個 HEAD commit 讀取兩者，並對每個資料庫指令版本提出提案，直到它在這個資料庫資料夾中被確認為止，除非這台機器的設定檔為該資料庫關閉了確認（`confirm_commands = off`）。版本包含定義，以及指令所指名、受追蹤的資料庫檔案的 HEAD blob ID。用 `topictree commands` 查看目前有效的定義。`topictree commands` 和 `topictree check` 都會回報指令檔的問題。

寫入模式：`edit` 接受任何變更；`append` 接受加在檔案內文末尾的文字，其他任何變更都要等使用者確認；`add-only` 接受新增檔案，不接受變更既有的檔案；在 `frozen` 資料夾裡，手動修改檔案內文要等使用者確認，TopicTree 自己寫進內文的內容會被拒絕，frontmatter 可以變。紀錄資料夾預設是 add-only，除非它那一項設了 `write: edit`：這時紀錄可以手動修改，但它的 `id`、`time`、`kind`、`host`、`ref`、`replaces`、`amends` 和 `parent` 維持不變，決定的 `## Words` 只能由使用者自己的 commit 修改，而且不會移除任何紀錄。使用者自己的 commit 通過每一種模式。

用範例看幾個鍵：資料夾、主題樹的封閉層級、狀態，以及帶有條目段落的頁面種類：

```yaml
format: 3
owners: [owner@example.com]
timezone: Europe/Berlin
paths:
  'records/': {kind: record}
  'pages/': {kind: page}
  'lists/': {kind: list}
  'tasks/': {kind: task}
  'projects/': {kind: project}
  'archive/': {write: frozen}
tree:
  levels: [area, system]
states:
  - todo: open
  - waiting: open
  - done: closed-done
  - dropped: closed-cancelled
kinds:
  project:
    path: "{title}.md"
    topic: required
    entries:
      - upper: "## Log"
        start: "- {date} {title}"
```

種類的 `path` 相對於它的資料夾（`{yyyy}`、`{mm}`、`{dd}`、`{date}` 和 `{title}` 是佔位符，還有種類允許的 `serial` 欄位的 `{<field>}`，例如 `"{number} {title}.md"`）；它的 `topic` 是 `required`、`optional`（沒寫時）或 `none`。

`about` 是資料庫用自己的話說明什麼該放進來、什麼不該放的地方，例如：

```yaml
about:
  - "In: the workshop's machines, tools and projects, and the decisions, tasks and notes about them."
  - "Out: customers' data; anything that belongs to another store."
```

沒有程式能檢查某樣東西該不該放進資料庫；`topictree settings` 會把這幾行連同每個資料庫共用的規則一起印出，讓下一個寫入的人（使用者或助手）先讀到它們。

## 主題樹與清單

每一筆紀錄（修正除外，它跟著它所修正的筆記），以及每一個有主題的種類的頁面，都歸在一個主題底下，也就是資料庫的樹上的一個節點。樹的上面幾層是封閉的：它們的值列在清單資料夾的一個檔案裡，檔名取自該層（預設為 `lists/area.md`），較低的封閉層級以縮排放在它們的上層之下。封閉值底下掛著開放主題，每一個由一筆 `topic` 紀錄建立，並用 `under:` 指出它掛在哪裡。

清單檔是 Markdown。值的那一行是 `- <value>: <one-line definition>`，改名或合併之後接 `(was: <old name>, …)`，不再使用之後接 `(retired)`；其他行是檔案自己的文字。每個清單欄位讀取它的檔案，預設是 `<lists>/<field>.md`，除非欄位用 `list:` 指定清單資料夾裡的另一個檔案，例如 `list: owner.md`（兩個欄位可以讀同一個檔案），任務可以等待的人放在 `<lists>/owner.md`。

值和主題名稱是小寫 ASCII 字母、數字和連字號，名稱在整棵樹裡不可重複。列在 `was:` 底下的名稱，會被當作它對應的值；已停用的值在已經寫出的地方仍然有效。

變更清單檔需要使用者確認。

## 紀錄

一筆紀錄是一個檔案 `<records folder>/<yyyy>-<mm>/<dd>/<id>.md`：兩行 `---` 之間是 YAML 標頭，接著是內文。它以換行結尾，使用 LF 換行，以 NFC 寫成，沒有 BOM。標頭的值不含換行；清單每行寫一個 `- value`。

每一筆紀錄都有：

- `id`：`<yyyymmdd>-<hhmmss>-<host>-<4 hex digits>`，取自紀錄的當地時間；它也是檔名，資料夾也來自同一個日期；
- `time`：同一個時間點，`YYYY-MM-DDTHH:MM:SS`，當地時間，不寫位移；
- `kind`：下面的種類之一；
- `host`：寫下它的機器，名稱和 id 裡的相同（小寫字母、數字和連字號）。

任何紀錄都可以有：`session`（寫下它的 Claude Code session id 的前 8 個字元）、`job`（寫下它的 job 名稱）、`test: yes`（只為測試而寫）、以及資料庫自己的欄位中該種類允許的那些。

| 種類 | 鍵 | 內文 |
|---|---|---|
| `decision` | `topic`；可選的 `also`、`detail`、`replaces: <id>` 或 `amends: <id>`（不能兩者並用）、`allow` | 陳述，接著三個非空的段落：`## Words`（使用者照打的原話，任何語言，每一段用引號括起來，例如 「」）、`## Premises`、`## Overrides`（沒有推翻任何東西時寫 "Nothing."） |
| `note` | `topic`；可選的 `also`、`detail` | 做了什麼和為什麼 |
| `fix` | `ref: <id of a note>` | 修正的內容 |
| `topic` | `slug`；`under`（主題的第一筆紀錄必填）；可選的 `also`、`related`、`names`；改名或合併時，`from: <topic>` 加 `op: rename` 或 `op: merge` | 一行說明（更新時可以省略） |
| `change` | `topic`、`page: <topic-pages folder><topic>.md`；頁面被移除時加 `op: removed` | 為什麼 check in 這個主題頁 |
| `refile` | `ref: <id of a decision or a note>`、`topic`；可選的 `also`、`detail` | 為什麼歸到那裡 |

- 任務是頁面，不是紀錄（見「任務頁」）：種類是 `todo` 或 `progress` 的紀錄是問題。
- `topic` 剛好放一個主題；`also` 列出這筆紀錄還涉及的其他節點；`detail` 只在設定開啟它的地方才有。
- `fix` 紀錄沒有主題：它算在它的 `ref` 所指名的那筆筆記的主題底下。
- 主題紀錄或 refile 紀錄上的 `clear: [<key>, …]` 會清除那些鍵。
- 決定上的 `allow` 列出使用者在自己的 `## Words` 裡看過、並同意照打的樣子保留的細節種類（見「commit 之前」）。
- 既不是 TopicTree 為該種類定的鍵、也不是該種類允許的已宣告欄位的鍵，是問題。

範例：

```
---
id: 20261110-100000-laptop-b001
time: 2026-11-10T10:00:00
kind: decision
host: laptop
topic: printer
replaces: 20261020-114500-laptop-5e10
---
The printer gets its address from a reservation on the router, never from a static setting on the printer.

## Words
「印表機改用路由器保留位址」

## Premises
The static setting on the printer was lost after power cuts.

## Overrides
20261020-114500-laptop-5e10, which kept a static address on the printer.
```

```
---
id: 20261112-100000-laptop-a001
time: 2026-11-12T10:00:00
kind: topic
host: laptop
slug: printer
under: network
---
The shared printer in the study: its address, drivers and supplies.
```

## 主題頁

主題頁 `<topic-pages folder><topic>.md`（新資料庫裡是 `pages/<topic>.md`）以 `# <Title>` 開頭，緊接著是指標行 `> Read this page through topictree now <topic>: the decisions in force shown there override it.`，然後有 `## What it is`、`## Current setup`、`## Rules and limits` 和 `## Pitfalls` 這幾個段落，只記錄現在的狀況。

- 使用者訂的規則是一個簡短的條目，附上它的適用範圍和理由，並引用它的決定的 id；沒有決定紀錄時，寫 "set by the user, <date>, <source>"。可以即時讀到的值，寫明去哪裡讀；其他的寫成 "as of <date>, <source>"。陷阱附上發現的日期和來源。其他主題只用名稱提及。
- 「」這類引號只在決定的 Words 裡把話歸給使用者，頁面裡不用。
- 主題頁的每一次 check-in，都和一筆 `change` 紀錄一起 commit；被移除的頁面要附一筆 `op: removed` 的紀錄。

## 任務頁

任務是任務資料夾裡的一個頁面，命名為 `<date> <title>.md`，除非 `kinds: task: path:` 另有指定：

```
---
id: 20261110-110000-laptop-c001
topic: printer
state: done
---
# Reserve an address for the printer

The router's admin page is under Network, DHCP.

## Log
- 2026-11-12 Reservation added on the router and checked after a restart.
- 2026-11-20 (after close) The vendor confirmed the firmware keeps the reservation.
```

- **Frontmatter**：`id`，格式同紀錄的 id；可選的狀態欄位（`state`，或 `kinds: task: state:` 所指名的欄位），是資料庫的狀態之一：TopicTree 會寫入它，沒有它的頁面視為處於資料庫的第一個未完成狀態（預設為 `todo`）；可選的 `topic`、`also`、`detail`、`parent: <task id>`、`owner`、`recheck`、`blocked_by`、`serial` 欄位的編號，以及資料庫自己的欄位中任務種類允許的那些。在預設的狀態中，`waiting` 需要 `owner` 或 `blocked_by`，`monitoring` 需要 `recheck` 日期；`deferred` 用於使用者延到某個指定時間的事，`dropped` 用於放棄的事。
- **條目**：條目段落裡的行（`## Log`，格式是 `- {date} {title}`，除非種類宣告了別的）。每一次狀態變更，都在同一個 commit 裡寫一個說明發生了什麼的條目。和任務上已有的某個條目相同的條目（日期、文字和欄位都相同）不會寫兩次，除非它伴隨著狀態變更（重新開啟之後再關閉，會再寫一次它的條目）。
- **關閉之後**：在已關閉狀態的任務上，之後加入的條目，標題以 `(after close)` 開頭，最後一個沒有這個標記的條目就是關閉條目。對已關閉的任務加入的其他條目，如果沒有改變它的狀態，會被拒絕。
- **編號欄位**：`serial` 型別的欄位，放 TopicTree 給每個新任務的一個編號，在整個資料庫裡不重複，屬於欄位的某個系列；手動編輯或合併帶進第二個相同編號的任務，是問題。編號在機器無法 push 時給出、同時卻已被遠端佔用時，由那台機器用 `topictree update <task> --renumber` 重新給一個。

## 宣告種類的頁面

資料庫可以在設定的 `kinds:` 底下宣告自己的頁面種類：每日頁、裝置頁、專案頁。這樣的頁面是它的種類所在資料夾（`paths` 的一項，帶 `kind: <name>`）裡的一個 Markdown 檔，位置由種類的 `path` 樣式指定；在有 `kind_key` 的資料庫裡，則是 frontmatter 指名該種類的任何頁面。

- **Frontmatter。** TopicTree 讀取 `id`、`topic`、`also`、`detail`，以及資料庫自己的欄位中該種類允許的那些（任務頁還有上面的那些鍵）。任何其他 frontmatter 鍵屬於資料庫自己。在每個鍵裡，YAML 把沒加引號的值在 ` #` 處結束，並把那一行其餘的部分當作註解：`topictree check` 會把這樣的值回報為問題，不論是在頁面還是種類的範本裡，而 `checkin` 會拒絕那個檔案，所以請把值加上引號，或把註解放在自己的一行。寫成 `#…` 的值（`issue: #10`）會被當作空值，並以同樣的方式回報：以 `#` 開頭的值要加引號，格式提示放在自己的一行。
- **Id。** 頁面的 id 是它的 frontmatter `id`，格式同紀錄的 id；或是 `id: date` 種類的 `<kind>-<date>`。`topictree checkin` 會給新頁面一個 id；手動時，照紀錄的寫法寫一個。
- **條目。** 種類的 `entries` 宣告段落（從 `upper` 標題到 `lower` 標題），以及每個條目開頭的那一行（`start`，一個範本，例如 `### {time} {title}`）。條目延伸到下一個條目的開頭，或它的段落結束處。在 `id: date` 且條目以時間開頭的種類上，條目名為 `<page id>#<HH:MM>`，否則依它在那個日期的條目中的位置，名為 `<page id>/<date>/<n>`。
- **核取方塊**在種類於 `checkboxes` 列出的標題底下：`- [ ]` 未完成，`- [x]` 完成，`- [-]` 丟棄。核取方塊名為 `<page id>/x/<fingerprint of its text>`。
- **錨點。** 條目或核取方塊第一行末尾的標記，一個空格、一個插入符號和字母、數字或連字號（`- [ ] buy the filter ^k3f9a2`），給項目一個留在原處的 id：`<page id>#^<anchor>`。只有這樣的 id、頁面的 id 或紀錄的 id，可以存放在別處，例如 `blocked_by`。
- **受保護的段落**（種類的 `protected` 標題）只能由使用者親手修改。

## 手動讀取

`topictree` 會替你做這些事（`topictree now <topic>`、`topictree topic list`、`topictree log <topic>`、`topictree find`）。沒有它時：

- **順序**：「後來」指 `time` 較晚，其次是 id 較大。
- **主題**：一筆 `topic` 紀錄建立一個主題（`slug`、`under`）。之後有相同 `slug` 的 `topic` 紀錄更新它，每個鍵取自最後一筆寫了它的紀錄。帶有 `from: <old>` 和 `op: rename` 或 `op: merge` 的紀錄，讓 `<old>` 停用：它的紀錄算在新的主題底下。合併的紀錄會在合併改變它們時，帶著兩個主題的其他名稱（`names`）和相關主題（`related`），因為每個鍵取自最後一筆寫了它的紀錄，否則留下來的主題會失去另一個的名稱和相關主題。加入一個值的紀錄（`topictree topic update <topic> --add-related <t>` 或 `--add-names <n>`）會列出完整的清單：主題原有的值，再加上新的值。
- **一個主題的紀錄和任務**：`git grep -l -E '^topic: <topic>$' -- records tasks`，每個先前的名稱都重複一次，再加上後來被 `refile` 搬到那裡的紀錄；`fix` 紀錄跟著它們的 `ref` 所指名的筆記。
- **有效的決定**：一個決定持續有效，直到另一個決定在 `replaces` 裡指名它。帶有 `amends: <id>` 的決定補充那個決定，並隨它一起失效。如果兩個決定取代同一個決定，由使用者決定哪一個有效。
- **未完成的任務**：狀態欄位是未完成狀態的任務頁。`parent` 把一個任務放在另一個任務底下。
- **修正**：`fix` 紀錄修正它的 `ref` 所指名的筆記；`refile` 紀錄取代它所指名的紀錄的 `topic`，有給的話，也取代 `also` 和 `detail`。
- **測試紀錄**帶有 `test: yes`（`git grep -l '^test: yes' -- records`；`topictree find --test`）。
- 寫下某筆紀錄的 **session**：`git grep -l '^session: <8 characters>' -- records`。

## 手動寫入（Writing by hand）

安裝了 `topictree` 的地方，請用它的指令：它們會寫入下面的檔案並檢查。要不透過它們修改資料庫：

1. 在分支上作業，絕不在機器的資料庫資料夾設定的分支上作業：在資料庫資料夾的 worktree 裡（`topictree worktree add <name>` 會從遠端目前的設定分支建出 `<store folder>.worktrees/<name>`，在它自己的分支上），或在另外的 clone 裡（`git clone <repository URL> <clone>`，然後從最新的設定分支開一個分支）。
2. 照上面各節說的寫檔案，每個 commit 只做一個操作：一筆紀錄；一個主題頁連同它的 `change` 紀錄；一次主題改名連同它的頁面搬移；一個任務頁，或一次狀態變更連同它的條目。
3. 走一遍「commit 之前」。安裝了 `topictree` 的地方，`topictree check file <path in the repository> <file on disk>` 檢查一個檔案，包括資料庫指令檔。在 worktree 裡，`topictree check -w <name>` 對照設定的分支，檢查整個分支。
4. 用「Commit 訊息」所說的訊息 commit，不帶 `Written-by: topictree`，那只有 TopicTree 自己的 commit 才帶。在 worktree 裡，`topictree git -w <name> commit` 會做這件事：它從那一筆新紀錄取標題和各行，或對沒有新增紀錄的變更，用 `-m` 給的訊息（摘要，然後空一行和內文）。手動時，把訊息寫到檔案，再用 `git commit --cleanup=whitespace -F <file>` commit：不這樣做的話，編輯器會丟掉以 `#` 開頭的行，例如決定的 `## Words`。
5. push 這個分支（`topictree git -w <name> push`，或 `git push -u origin <branch>`）；絕不使用 `--no-verify`，不論在 worktree 還是資料夾裡。開一個 pull request 到設定的分支，描述以「變更這個 repo」的揭露行結尾：`topictree pr create <name>`、主機自己的工具，或它的網頁。使用者審查並合併它。
6. 合併之後，每台機器的資料庫資料夾在下一次同步時帶入這些 commit。其中的外洩會在那台機器上引發 ALERT；其他問題由 `topictree check` 列出。用另一個 pull request 和一筆修正紀錄，來修正錯誤。

### 新增紀錄（A new record）

- 時間只取一次，用資料庫的時區：`TZ=<the store's timezone> date +'%Y%m%d-%H%M%S %Y-%m-%dT%H:%M:%S'` 印出 id 的開頭，以及同一個時間點的 `time` 值。
- 主機：資料庫資料夾所用的機器名稱（`git -C <store folder> config topictree.host`），沒有資料庫資料夾的機器則用另一個小寫的名稱。
- 四個隨機的小寫十六進位數字，例如取自 `od -An -N2 -tx1 /dev/urandom | tr -d ' \n'`。
- 檔案：`records/<yyyy>-<mm>/<dd>/<id>.md`，標頭如上（`id`、`time`、`kind`、`host`，然後是該種類的鍵），內文放在結尾的 `---` 之後。
- 它的 `topic` 和 `also` 指名樹的節點；`ref`、`replaces` 和 `amends` 指名種類正確的既有紀錄。

### 頁面（A page）

- 主題頁：編輯 `pages/<topic>.md`（在主題頁資料夾裡），保持「主題頁」裡的格式，並連同一筆 `change` 紀錄（`topic`、`page: pages/<topic>.md`、說明原因的一行）一起 commit。要移除它，刪掉檔案，並連同一筆帶有 `op: removed` 的 `change` 紀錄一起 commit。
- 任務頁或宣告種類的頁面不需要 `change` 紀錄：寫在它的種類的路徑所指的地方，附上它的種類要求的 frontmatter。任務的狀態變更連同一個說明發生了什麼的條目；結案後加入的條目以 `(after close)` 開頭。

### 主題

- 新的開放主題：一筆 `topic` 紀錄，帶新的 `slug`、`under: <its home>` 和一行說明。
- 變更它的說明或鍵：一筆有相同 `slug` 的 `topic` 紀錄，只放有變的部分。
- 把 `<old>` 改名為 `<new>`：一筆 `topic` 紀錄 `slug: <new>`、`from: <old>`、`op: rename`；在同一個 commit 裡，主題頁 `<old>.md`（如果有）搬到 `pages/<new>.md`，它的指標行改指名 `<new>`。把 `<old>` 合併到既有的 `<new>`：`op: merge`；合併讓留下來的主題多了一個值，或 `related` 指名了這兩個主題之一時，它的紀錄也要列出兩個主題的 `names` 和 `related`（每個值一次；`related` 不指名這兩個主題，其中沒有剩下任何值時，紀錄寫 `clear: [related]`；`names` 不含留下來的主題的名稱），因為鍵取自最後一筆寫了它的紀錄；兩者都有頁面時，先把它們整理成一個。
- 封閉值的變更，靠編輯樹的清單檔。

### 修正

絕不刪除紀錄，也絕不編輯只能新增的紀錄資料夾（預設）裡的紀錄。筆記錯了：用 `fix` 紀錄。紀錄歸錯主題：用 `refile` 紀錄。決定改變了：用新的決定，附上使用者的原話，和 `replaces`（舊的不再有效）或 `amends`（它補充舊的，並隨它一起失效）。任務結束了：把它的狀態設為已關閉的狀態，並附上關閉它的條目。`topictree check` 列為損壞的紀錄，只有經使用者確認才就地修復（`topictree repair`）。

### commit 之前

這些在機器的資料庫資料夾裡會被拒絕；不論它們從哪裡進來，`topictree check` 都會列出：

- 在只能新增的紀錄資料夾裡，變更過的紀錄，或被移除的紀錄（標記了 `test: yes` 的紀錄可以移除）；被移除的 `topictree.yaml`；
- 在紀錄、主題頁、清單和任務資料夾裡，不是一般檔案的檔案（符號連結、可執行檔、子模組），以及是 git 衝突標記的行；
- 違反上面格式的紀錄或頁面：不是有效 YAML 的標頭、缺少或不認得的鍵、互相不一致的 id、時間和資料夾、不認得的主題或清單值、沒有指向任何紀錄的指標、少了三個段落的決定、資料庫沒有的狀態、資料夾的寫入模式不接受的變更；
- 主題頁資料夾裡名稱不是主題的檔案，或那裡的子資料夾裡的檔案；
- 資料庫的路由擋下的變更（見「變更這個 repo」）；
- 紀錄、頁面、清單檔、設定或 commit 訊息裡，看起來像金鑰或 token、私密金鑰、密碼（在 URL 裡，或在它的標籤之後）的行，以及在資料庫設定開啟它們的地方，e-mail 地址、電話或身分證字號、街道地址，或資料庫自己加上的內容。把這樣的值拿掉；絕不要改變它的樣子（拆開、編碼、拼寫出來）來繞過拒收規則。
  - 拒收規則會放行模稜兩可的樣式：一串看起來像電話或身分證字號的數字，只有緊接在說明它的字詞旁邊才算；密碼標籤後的值，只有含數字、而且後面沒有接字詞時才算。沒有任何 `paths` 項目涵蓋的資料庫自己的檔案不檢查，任何檔案的名稱也不檢查；`asset` 資料夾裡的檔案受拒收規則約束，但 TopicTree 視為非文字的檔案除外（不以 `.md` 結尾、而且不是有效 UTF-8 或含有零位元組的檔案），任何拒收檢查都不讀它：讓金鑰和個人資料不進這樣的檔案，仍由寫入的人負責。金鑰、token、e-mail 地址和街道地址不需要上下文。`@` 之前是 `noreply` 或 `no-reply` 的 e-mail 地址會放行。
  - 資料庫的 `refuse` 設定決定哪些種類適用。預設拒收金鑰、token 和密碼，不拒收個人資料：`personal_data: true` 開啟那一組，`secrets: false` 關閉另一組，`allow` 放行個別種類，`add` 拒收更多：資料庫自己的拒收規則，在拒收訊息中以它們的標籤稱呼；單獨一個內建種類的名稱，會開啟那個種類；或是內建種類的名稱加一個 `match`，取代那個種類的拒收規則。`topictree settings` 在「Refusals」下印出資料庫設定了什麼。`add` 項目放的是樣式，絕不是機密本身：`topictree.yaml` 在 repo 裡。
  - 決定的 `allow` 只在它的 `## Words` 裡放行它所指名的種類，其他地方都不放行：拒收規則拒收使用者自己的話時，把被拒收的部分給使用者看（指出金鑰、token 或密碼在哪裡，而不是重複它），讓他們選擇：照打的樣子保留、重打、把那一段剪掉並加上標記，或跳過這個決定。只有在他們明確同意保留之後，才寫 `allow`。commit 訊息絕不帶這樣的細節。

沒有任何東西檢查這些；它們靠判斷：

- Words 規則：決定的 `## Words` 放使用者自己照打的原話，每一段用引號括起來，複製自使用者自己的訊息，或逐字保留它的紀錄；另一個助手的改寫或摘要不是他們的話，沒有使用者自己的話，就不記錄成他們的決定。其他內文用資料庫的語言寫，除了使用者口述、要放進資料庫檔案的一行（「加一行：…」），那一行照原樣保留，不論資料庫的語言。
- 因為拒收規則會放行模稜兩可的樣式，沒有標籤的聯絡資料或密碼，仍然要擋在外面。不確定時，就不要寫。

## Commit 訊息（Commit messages）

每個 commit 都說明，只看 `git log` 就能讀到：做了什麼、在哪個主題、寫了什麼、為什麼；變了什麼，則是 commit 的 diff。TopicTree 自己的 commit 遵循這個慣例，除非資料庫設了 `trailers: false`；手動的 commit 也遵循它。

標題指出操作和它的對象，最多 72 個字元（較長的標題會被截斷，並以「…」結尾）；最後的句點會去掉。`<topic>` 是紀錄的主題：

| 操作 | 標題 |
|---|---|
| 決定 | `decide <topic>: <the statement's first line>`；取代或補充另一個決定的：`decide <topic> (replaces): …` 或 `decide <topic> (amends): …` |
| 筆記 | `note <topic>: <its first line>` |
| 修正 | `fix <topic>: <the first line of the record corrected>` |
| 重新歸檔 | `refile <topic>: <the first line of the record refiled>` |
| 主題 | `topic add <topic>: <description>`；`topic update <topic>: <description>`；`topic rename <old> -> <new>`；`topic merge <old> -> <new>`；樹的新封閉值：`topic add <value> (closed value): <definition>` |
| 新頁面 | `add <kind> <topic>: <title>`，例如 `add task printer: Reserve an address for the printer` |
| 任務的狀態 | 未完成狀態：`update task <topic> (<state>): <title>`；closed-done 狀態：`close task <topic>: <title>`；closed-cancelled 狀態：`drop task <topic>: <title>`；任務如果有編號，編號放在標題之前 |
| 條目 | `entry <kind> <topic>: <the entry's first line>` |
| 核取方塊 | `checkbox <kind> <topic>: <its text>`；它的狀態：`update checkbox <kind> <topic> (<state>): <its text>` |
| 頁面的欄位 | `update <kind> <topic>: <the fields>` |
| 手動編輯後 check in | `checkin <path>, <path>…: <why>`，最多三個路徑，排序過，被移除的標上 `(removed)`；更多時用 `checkin <n> files: <why>`；只有給了原因時才有 `: <why>` |
| TopicTree 的其他寫入 | 指令自己的用語和它寫入的內容，例如 `value add <field> <value>: <definition>`、`anchor <kind> <topic>: <the item>`、`repair <path>`、`init <host>: topictree.yaml`、`sync <host>: merge <n> commits from origin/<branch>` |
| 其他 | 變更的簡單摘要 |

頁面沒有主題時，它的標題省略 `<topic>`。

內文在一個空行之後，是紀錄的全部文字，或狀態變更的條目文字。然後，再空一行之後，是這幾行，依這個順序：

- 操作的對象（如果有）：`Replaces: <id> <first line>` 或 `Amends: …`（決定）、`Corrects: …`（修正）、`Refiles: …`（refile）；
- `Record: <path of the record>`，在紀錄的 commit 上；
- `Op: <operation>`：標題的前幾個字（`decide`、`note`、`topic add`、`add`、`entry`、`checkin`、…），但任務或核取方塊的狀態變更帶 `Op: update`，包括 `close task …` 或 `drop task …` 的標題；
- `Topic: <topic>`，每個主題一行，主要的在前，然後是每個 `also` 值；改名或合併時，先是舊名稱，再是新名稱；refile 時，先是它設定的主題，再是它取代的那一個；
- `Session: <first 8 characters of the session id>`，在 Claude Code session 裡寫的時候；`Job: <name>`，由有名稱的 job 寫的時候；
- `Written-by: topictree`，只在 TopicTree 自己的 commit 上；
- 最後，產品的署名行，在助手的產品有加的時候。

一個例子，TopicTree 自己的 commit：

```
note printer: Moved the printer to a reserved address

Moved the printer to a reserved address; the static setting kept failing after power cuts.

Record: records/2026-11/12/20261112-083015-laptop-3f2a.md
Op: note
Topic: printer
Session: 1a2b3c4d
Written-by: topictree
```

## 查詢歷史

- `git log --oneline` 列出標題；`git log --stat` 加上變了什麼；`git show <commit>` 顯示一個 commit。
- 一個主題：`git log --grep='^Topic: <topic>$'`，被改名或合併的主題的每個先前的名稱都重複一次（`topictree log <topic>` 會自己跟著名稱走）。
- 一種操作：`git log --grep='^Op: update$'`（狀態變更和欄位更新）。一個 session：`git log --grep='^Session: <8 characters>$'`。兩個條件一起：兩個 `--grep` 選項加 `--all-match`。
- 頁面的歷史：`git log --follow -p -- <path>`。紀錄的 commit：`git log -- <path of the record>`。
- `topictree git log`、`show` 和 `diff` 在機器的資料庫資料夾或 worktree（`-w <name>`）裡執行這些讀取，選項相同。

## 機器的 TopicTree 資料夾該放哪裡（Where a machine's TopicTree folder goes）

每台機器一個資料夾，放在重開機後仍保留的儲存空間上，由那台機器上的每個助手 session 共用。

- 沒有任何 session 的工作目錄（主要的，或用 `--add-dir` 加入的）是這個資料夾、位於它裡面，或包含它，先解析符號連結再比較：session 可以不經詢問就變更它的工作目錄裡的檔案，而這個資料夾只透過 `topictree` 變更。
- 所以資料夾放在 session 啟動所在的那些資料夾旁邊，絕不在其中一個裡面，也絕不是家目錄本身；在其他任何 repo 的受追蹤檔案之外，或被那個 repo 忽略；不在助手的設定資料夾底下（例如 `.claude`）。
- `topictree init` 會設定任何空的資料夾。助手的 shell 裡呼叫 `topictree` 時，如果它啟動所在的工作目錄與這個資料夾重疊，會發出警告；它看不到用 `--add-dir` 加入的資料夾。
- 旁邊有兩個資料夾，和這個資料夾一樣在任何 repo 之外：`<folder>.worktrees/`，它給手動變更用的 worktree，以及 `<folder>.key/`，這台機器給這個 repo 的專屬金鑰（`topictree setup key`），沒有任何 session 讀取或印出它。

## 變更這個 repo

- TopicTree 自己的寫入，依每個路徑的路由進到設定的分支：`main`（直接進到分支）、`ask`（使用者先確認變更）、`pr`（放在自己的分支上，開一個由使用者合併的 pull request）或 `refused`（只有使用者可以改這個路徑）。對 `topictree.yaml`、指令檔或清單檔的變更，以及對紀錄的修復，即使沒有為它們寫路由，也需要使用者確認。更嚴格的路由（`pr`、`refused`）仍然適用。如果變更移動了 `commands:` 設定，確認規則同時涵蓋舊路徑和新路徑。
- 使用者自己的 commit（作者 e-mail 列在 `owners` 底下）通過每一種路由。助手的一般 git commit，在機器的資料庫資料夾裡受路由和格式約束；在 worktree 裡，它走 pull request，使用者的合併就是確認。
- pull request 由使用者以 merge commit 合併，絕不用 squash 或 rebase，讓每個 commit 和它的各行都留在歷史裡。TopicTree 從不合併。
- AI 撰寫的貢獻：助手在這個 repo 裡寫的每個 pull request 描述、issue 或留言，以一行結尾，`🤖 Written by an AI assistant (<product>).`，或在使用者和助手一起寫時，用 `🤖 Written with an AI assistant (<product>).`；助手從 `topictree settings` 取得這條規則，`topictree pr` 會註明沒有它的描述。它們的 commit 保留它們的產品慣用的署名。

## 程序（Procedures）

遵循這些程序：從歷史中移除外洩資料、修復 CRLF 換行的簽出、在分支改寫後重設資料庫資料夾、切斷一台機器的存取、或移除測試紀錄。[procedures.md](procedures.md)
