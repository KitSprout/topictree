# 操作範例

[English](how-to.md) | **繁體中文**

本頁是英文版的翻譯，兩者不一致時以英文版為準。

常見工作的簡短做法：照順序要輸入什麼。每一節最後都連到[使用指南](guide.zh-TW.md)，指南說明各部分如何運作；安裝和快速開始在 [README](../README.zh-TW.md)。

## 在第一台機器上建立資料庫

開始使用 TopicTree 時做一次。

1. 用 README [安裝](../README.zh-TW.md#安裝)一節的那一條指令，安裝 `topictree`。
2. 在你的 git 主機上建立資料庫的 repo，並把 `template/` 的檔案 commit 進去，做法和 README [快速開始](../README.zh-TW.md#快速開始)的第 1 步一樣（如果 `git config user.name` 或 `git config user.email` 沒有印出任何東西，先設定 git 的名字和 e-mail）。
3. 建立資料庫資料夾，給這台機器取名字，並填入你自己 git commit 用的 e-mail：`topictree init --host laptop --remote git@github.com:you/notes.git --branch main --name notes --owner you@example.com`。它會把 repo clone 到 `~/topictree/notes`（遠離你的專案資料夾），寫入資料庫的 `topictree.yaml` 並 push。
4. 如果它以 3 結束，並警告不需要提示就能 push 的條件還沒成立，就給資料庫資料夾一個自己的憑證（在 GitHub 上用 `topictree setup key`，照它說的再執行一次），然後執行 `topictree sync`。
5. 加入第一個主題：`echo 'The UPS and its shutdown rules.' | topictree value add area ups`。新增頂層值會成為提案：它以 1 結束、什麼都不寫，並印出加入它的 `topictree confirm …` 指令。
6. 你同意之後，把那個確認指令完全照印出的樣子執行：`topictree confirm <id> '<text>'`。主題就加入並 push 了。
7. 寫第一則筆記：

   ```
   topictree add note --topic ups <<'EOF'
   Replaced the UPS battery; the runtime test passed.
   EOF
   ```

8. 用 `topictree now ups` 讀回來。它會列出這個主題目前有效的決定、未完成的任務和主題頁。

更多：[設定一台機器](guide.zh-TW.md#設定一台機器)、[資料庫裡有什麼](guide.zh-TW.md#資料庫裡有什麼)、[指令](guide.zh-TW.md#指令)。

## 加入第二台機器

另一台機器要使用同一個資料庫時做。

1. 在那台機器上安裝 `topictree`，並確認它的 git 登入能存取這個 repo。
2. 用同一個 repo 和這台機器自己的名字建立資料庫資料夾：`topictree init --host desktop --remote git@github.com:you/notes.git --branch main`。不加 `--name` 和 `--owner`。
3. 如果它以 3 結束，並警告不需要提示就能 push 的條件還沒成立，就給資料庫資料夾一個自己的憑證（在 GitHub 上用 `topictree setup key`，照它說的再執行一次），然後執行 `topictree sync`。
4. 看看第一台機器寫了什麼：`topictree now`。它列出未完成的任務，`topictree now ups` 則列出主題的決定和主題頁。
5. 在這裡寫一些東西：

   ```
   topictree add note --topic ups <<'EOF'
   The desktop reads the same store.
   EOF
   ```

6. 在第一台機器上執行 `topictree sync`。它會納入桌機的 commit；寫入和讀取本來就會自動做這件事，所以 `sync` 只是讓它現在就發生。
7. 在任一台機器上執行 `topictree status`。沒有事需要你處理時，它會印出 `Nothing waits:`。

更多：[設定一台機器](guide.zh-TW.md#設定一台機器)、[同步，以及兩台機器改了同一個檔案時](guide.zh-TW.md#同步以及兩台機器改了同一個檔案時)、[一台機器上的多個資料庫](guide.zh-TW.md#一台機器上的多個資料庫)。

## 日常搭配助手使用

Claude Code（或其他助手）幫你保管紀錄時做。

1. 先啟動 Claude Code 一次，然後預覽 setup 會安裝什麼：`topictree setup claude --check`。它列出 skill 檔案和權限項目，什麼都不寫。
2. 安裝它們：`topictree setup claude`。助手的 skill 由程式和資料庫自己的政策組成；確認變更的指令，以及改動機器設定的指令，執行前助手都會先問你。
3. 在專案資料夾（不是資料庫資料夾）開一個新的 session；session 開始時會讀取 skill。
4. 問有什麼在等待：「TopicTree 裡有什麼在等待？」助手會執行 `topictree status` 和 `topictree now`，要看單一主題時執行 `topictree now <topic>`。
5. 請它用你的原話記下一個決定。它會執行像這樣的指令，紀錄會保留原話、前提和它推翻了什麼：

   ```
   topictree add decision --topic ups <<'EOF'
   Shut the server down when the UPS has 5 minutes left.

   ## Words
   「Shut the server down when the UPS has 5 minutes left.」

   ## Premises
   - The server needs 3 minutes to shut down.

   ## Overrides
   Nothing.
   EOF
   ```

6. 請它關閉一個任務。它會執行 `topictree update <task> --set state=done`，並在 stdin 給一行說明做了什麼；任務的狀態和它的結束條目會一起寫入。
7. 自己確認或捨棄它提出的提案（[確認或捨棄提案](#確認或捨棄提案)）。
8. 自己執行會改動機器的指令：`topictree init` 和 `topictree setup claude`。助手執行 `topictree upgrade` 只會留下一個提案，由你確認（[升級與回退](#升級與回退)）；你在自己的終端機執行 `topictree upgrade`，則由它直接完成升級。

更多：[搭配 Claude Code](guide.zh-TW.md#搭配-claude-code)、[任務](guide.zh-TW.md#任務)、[路由、提案與確認](guide.zh-TW.md#路由提案與確認)。

## 確認或捨棄提案

寫入印出 `proposed <id>` 並以 1 結束時做：提案是等你同意的變更，你同意之前什麼都不會寫。

1. 列出在等待的項目：`topictree status`。每個提案都有它的 id、路徑和建立時間。
2. 讀其中一個：`topictree status <id>`。它顯示變更現在的樣子、確認它的指令，以及捨棄它的指令。
3. 如果你同意，把確認指令完全照印出的樣子執行：`topictree confirm <id> '<text>'`。文字就是變更本身；如果資料庫已經有新的變動，`confirm` 會給出一個較新的指令，改執行那個。
4. 如果不同意，捨棄它：`topictree discard <id>`。什麼都不會寫。
5. 再看一次：`topictree status`。提案不見了，沒有其他待辦事項時會出現 `Nothing waits:`。
6. 在另一台機器上，執行 `topictree sync` 或任何讀取指令。確認過的變更會在下一次同步時到達；提案留在建立它的那個資料庫資料夾裡，絕不 push。

更多：[路由、提案與確認](guide.zh-TW.md#路由提案與確認)、[手動修改](guide.zh-TW.md#手動修改)。

## 升級與回退

有新的 release，或你安裝的版本不合用時做。

1. 在每一台會寫入資料庫的機器上，先執行 `topictree sync`。
2. 執行 `topictree status`，並確認或捨棄每個在等待的提案（[確認或捨棄提案](#確認或捨棄提案)）；把 `files not checked in:` 之後列出的、你自己的修改 check in 或還原（`topictree checkin <path>`，主題頁要加 `--why '<one line>'`），並確認 check in 產生的提案。
3. 執行 `topictree check`，這樣你就能分辨目前已有的問題，和新版本才會報告的問題。
4. 問有沒有較新的 release：`topictree upgrade --check`。它不下載、也不寫入任何東西。
5. 升級：`topictree upgrade`。有提案在等待或有 commit 尚未 push 時，它會點名每個資料庫並停止；在助手的 shell 裡，它會改為留下一個升級提案讓你確認。
6. 執行 `topictree version`。它會寫出新的版本；其他每台機器也照同樣方式做。
7. 再執行一次 `topictree check`，並照 Release 說明裡其餘的升級步驟做。
8. 要回退，用較舊的版本執行 `topictree upgrade --version <X.Y.Z>`，最多回到 0.13.0。它會先做備份，並為停在另一個版本的資料庫印出要執行的那一行指令。回退之後再安裝 0.14.0 或更新的版本，不會把回退時略去的設定帶回來；它們在 TopicTree 設定資料夾的 `backups/config-before-downgrade` 裡，要的就手動複製回去。

更多：[升級](guide.zh-TW.md#升級)、[備份](guide.zh-TW.md#備份)、[離線安裝](guide.zh-TW.md#離線安裝)。

## 停止之後的復原

`topictree sync` 或某次寫入停下來、有 commit 在等著 push 時做。助手遇到停止時，由 skill 的 `stops.md`（在 Claude Code 設定資料夾的 `skills/topictree/` 裡）告訴它怎麼做。有兩種停止這裡沒有涵蓋：ALERT（別處來的 commit 帶進了看起來像金鑰、密碼或個人資料的內容），以及遠端分支被改寫。TopicTree 會印出處理的步驟，完整內容在資料庫 README 的 [程序（Procedures）](../template/README.zh-TW.md#程序procedures)一節。

1. 執行 `topictree sync`，讀它的第一行：`sync: stopped, <reason>` 或 `sync: refused, <reason>`。結束碼 3 表示有 commit 在等著 push。
2. 執行 `topictree status`。它顯示尚未 push 的 commit，以及同步落後多久。
3. 看到 `sync: stopped, conflict in <path>`（兩台機器改了同幾行）時，執行 `topictree resolve`。它會把這台機器上起衝突的 commit 擱到一旁，納入遠端的版本，push 其餘部分，並把兩個版本都印出來。
4. 在檔案現在的樣子上重做每一個擱在一旁的變更，並用 `topictree checkin '<path>'` check in（或重新執行那次寫入），然後執行 `topictree resolve --drop <n>`。兩個版本對同一件事有不同的值時，由你選擇。
5. 看到 `sync: stopped, uncommitted change in <path>` 時，那個檔案有一項還沒 check in 的變更：如果是你自己的修改，執行 `topictree checkin <path>`（主題頁要加 `--why '<one line>'`）；如果不是，就不要動那個檔案，問清楚是誰改的。那一行下面的訊息若說了別的步驟（手動暫存的檔案或連結擋在那裡），就照它做。
6. 看到 `sync: stopped by the check before the push: <problem>` 時，讀它指出的問題和修正方式；`topictree status` 會再說一次，並說明從什麼時候開始。在後來的 push 前檢查通過之前，push 都會被擋住：例如另一台機器改了設定之後；或者問題出在某筆紀錄的內容時，你用 `topictree repair` 確認了對那筆紀錄的修復之後。等待中的全部隨後會被 push 出去，最晚在下一次 `topictree sync`。不要加只是掩蓋問題的 commit；助手也被告知同樣的事。
7. 停止訊息指出遠端取走了一個編號時，執行它印出的 `topictree update <task> --renumber`；其他的停止，例如遠端是較新的格式（[升級與回退](#升級與回退)）或連不上遠端，訊息會說明需要什麼。
8. 再執行一次 `topictree sync`。第一行會是 `sync: pushed <n>` 或 `sync: nothing to push`。

更多：[同步，以及兩台機器改了同一個檔案時](guide.zh-TW.md#同步以及兩台機器改了同一個檔案時)、[檢查、警示與修復](guide.zh-TW.md#檢查警示與修復)、[手動修改](guide.zh-TW.md#手動修改)。

## 整理主題

當 `topictree topic list` 的最後幾行有一行以 `note: nearly the same names:` 開頭，或主題樹變得雜亂時，用這個做法。兩個名稱只差字母大小寫、空格、連字號、底線（兩個數字之間的除外：`x-1-2` 和 `x-12` 不同），或複數詞尾時，就算幾乎相同。

1. 先看有哪些：`topictree topic list`。接近結尾的一行（有未簽入頁面時，在那一行之前）列出幾組名稱（最多十組，最近才命名或才有其他名稱的那組排最前面），寫成 `<a> and <b>`：`<a>` 是名稱較新的主題，`<b>` 是另一個主題，或封閉樹的一個值。括號裡的名稱，例如 `ceiling-light and lamp ("ceiling light")` 的 `"ceiling light"`，是對上的那個其他名稱。
2. 每一組先判斷：兩者是兩件事，還是同一件事。合併之後，只有你能決定復原（見[取消一次合併](#取消一次合併)），所以助手合併之前要先問你。
3. 是兩件事：`topictree topic update <a> --add-related <b> </dev/null`。從此這一組不再出現在提示裡，同步之後每台機器都是如此。
4. 是同一件事：`topictree topic merge <a> <b> </dev/null`。`<a>` 併入 `<b>`，`<b>` 會保留兩者的其他名稱和相關主題（新紀錄放不下的除外；有東西沒保留時，會有一則提示說明），`<a>` 的名稱也會帶到 `<b>`。如果 `<b>` 是封閉樹的值，合併會被拒絕，拒絕訊息會說明如何把 `<a>` 算在該值之下。
5. 把主題放到樹中別的位置：`topictree topic update <topic> --under <node>`。
6. 把一個主題拆成兩個：先建立新主題，`echo 'One line about it.' | topictree topic add <new> --under <node>`；用 `topictree find --topic <topic>` 列出舊主題的紀錄；再把屬於新主題的紀錄逐一搬過去，原因從標準輸入給：`topictree refile <id> --topic <new> <<'EOF'`，接著 `Why it belongs here.` 與 `EOF` 各自成一行。

更多：[指令](guide.zh-TW.md#指令)（`topic list`）、[手動修改](guide.zh-TW.md#手動修改)。

## 取消一次合併

當你把 `<a>` 併入 `<b>`，後來發現兩者其實是兩件事時，用這個做法。只有你能決定：助手執行步驟 3 的 commit 會被拒絕，它在步驟 2 提出的提案也要等你確認。

下面的 `pages/` 是主題頁的資料夾；`topictree settings` 的 Folders 表格若列出別的資料夾，就用那一個。

1. 找到那次合併。在資料庫資料夾裡執行 `git grep -l -E --all-match -e '^op: merge' -e '^(from:|  -) "?<a>"?$'`，會列出可能是它的檔案的路徑（`<id>` 是檔名去掉 `.md`）；`slug:` 是 `<b>`、`from:` 底下是 `<a>` 的，就是合併的紀錄。兩台機器在同步前各自合併過同一組時，會留下兩筆紀錄，每一筆都要移除：每一筆各做一次步驟 2 或 3。
2. 資料庫的 `topictree.yaml` 有 `remove_records: true` 時，執行 `topictree repair <id> --remove </dev/null`。看清楚提案：只移除一個檔案，有 `op: merge`，`from:` 底下是 `<a>`。然後原樣執行它印出的 `topictree confirm …` 指令。
3. 沒有這個設定時，`repair` 會拒絕，移除要靠你自己的 commit：`git rm <步驟 1 列出的路徑>`，再 `git commit -m 'Take back the merge of <a> into <b>'`，再 `topictree sync`。你的 git e-mail 必須是資料庫 `owners:` 裡的一個；用別的 e-mail，hook 會拒絕這個 commit，所以改正 e-mail 即可。
4. 確認：`topictree topic list` 看得到 `<a>` 和 `<b>`，各自一行。如果沒有，還有別的合併紀錄：同一組的（`<a>` 旁顯示 `[was: <b>]` 時，是反方向合併的，步驟 1 改搜尋 `<b>`），或 `<a>` 併入另一個主題的（清單會在那個主題旁顯示 `[was: <a>]`）。照步驟 1 找出來，也移除。
5. 合併搬走的頁面，現在在 `<b>` 的名稱下。`<b>` 原本沒有頁面時，把它放回去：`mv pages/<b>.md pages/<a>.md`，再 `topictree checkin pages/<b>.md pages/<a>.md --why '<why>'`，再執行它印出的 `topictree confirm …`。不要用 `git mv`。兩者原本都有頁面，而 `<a>` 的在合併之前已併入 `<b>` 的時，`<a>` 就沒有頁面：它的內容在 `git log -p -- pages/<a>.md` 裡，或重新寫。
6. 之後歸在 `<b>`、但屬於 `<a>` 的東西要搬回去：筆記或決定用 `topictree refile <id> --topic <a> <<'EOF'`，接著原因與 `EOF`；任務用 `topictree update <task> --topic <a> </dev/null`。
7. 只有在合併之後替 `<b>` 加過名稱或相關主題時才需要：加入的留在 `<b>`，而且 `<b>` 在那份清單裡也還留著它從 `<a>` 拿來的。把 `<b>` 的清單重新給一次：`topictree topic update <b> --names '<它的名稱>' --related '<它的相關主題>' </dev/null`。
8. 最後當成兩件事結束：`topictree topic update <a> --add-related <b> </dev/null`，這樣 `topic list` 就不再列出這一組。再執行 `topictree check`：結尾是 `No problems.`

更多：[檢查、警示與修復](guide.zh-TW.md#檢查警示與修復)、[手動修改](guide.zh-TW.md#手動修改)。

## 指南裡還有

- 自己的指令：[自訂指令](guide.zh-TW.md#自訂指令)。
- Pull request：[路由、提案與確認](guide.zh-TW.md#路由提案與確認)說明 `pr` 路由，[手動修改](guide.zh-TW.md#手動修改)說明 worktree 和 `topictree pr create`。
- 排程 job：[Job 與腳本](guide.zh-TW.md#job-與腳本)。
