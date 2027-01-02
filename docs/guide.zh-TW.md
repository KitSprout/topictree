# TopicTree 使用指南

[English](guide.md) | **繁體中文**

給使用 TopicTree 的人看的完整說明：設定一台機器、資料庫裡有什麼、各個指令、任務、確認、同步、檢查、讓機器離開資料庫，以及 TopicTree 保證什麼。[README](../README.zh-TW.md) 是精簡版；常見工作的簡短做法見[操作範例](how-to.zh-TW.md)；建置與發布見 [development.zh-TW.md](development.zh-TW.md)。

## 設定一台機器

每台機器需要 git 2.38 以上、一個 POSIX shell（Windows 上用 Git for Windows 附的 Git Bash），以及一個能讓非互動式的 `git push` 推到資料 repo 的憑證。TopicTree 自己的 git 會捨棄那些把它導向別的 repo、設定或程式的變數（如 `GIT_DIR`、`GIT_CONFIG_GLOBAL`、`GIT_SSH_COMMAND`、`GIT_ASKPASS`、`SSH_ASKPASS`）、會削弱或洩漏其網路呼叫的變數（`GIT_SSL_NO_VERIFY`、`GIT_CURL_VERBOSE`、`GIT_TRACE` 系列），以及 Git for Windows 的 `GIT_REDIRECT` 系列變數，會從 `GIT_ALLOW_PROTOCOL` 中移除 `ext`（限制 git 的清單其餘部分保留），也從不執行 `core.fsmonitor` 程式，這樣任何 session 都無法透過 git 自己的變數把它導向別的設定或程式：憑證必須來自資料庫資料夾自己的金鑰（步驟 3）、資料庫資料夾自己的 git 設定，或使用者或系統的 git 設定檔。它一律顯示未追蹤的檔案（新的資料夾只列一行），不論使用者的 `status.showUntrackedFiles` 為何，`topictree git` 也一樣。它照單全收 `HOME` 與 `XDG_CONFIG_HOME`（使用者 git 設定檔的所在；改動它們的 session 可以決定 git 讀哪個使用者設定檔）以及環境中的 TLS 與 proxy 設定（`GIT_SSL_CAINFO`、`SSL_CERT_FILE` 等 CA 檔，與 `HTTPS_PROXY`）。

**新的資料庫。** 在還沒有 `topictree.yaml` 的 repo 裡，加上 `--owner` 執行 `init`，它會加入寫有 `format: 3` 的 `topictree.yaml`，以及四個起始的 `paths` 項目：`records/`、`pages/`（主題頁）、`lists/` 和 `tasks/`（資料夾本身要等放入第一個檔案時才會出現），並 push。在全新的空資料 repo 上，分支還沒有任何 commit，這就是分支的第一個 commit。程式 repo 的 `template/` 資料夾包含一份簡短、由資料庫擁有者填寫的 README 和它的繁體中文翻譯，`docs/` 裡 TopicTree 的格式說明和維護程序，以及 `.gitattributes`。由使用者在 `init` 之前或之後 commit 這些檔案。此後 README 屬於擁有者；TopicTree 有新版說明時，只替換 `docs/` 裡的這些檔案。主題樹還沒有任何值：第一次使用 `--topic` 之前，用 `topictree value add area <value>` 加入最上層的值（`area` 是新資料庫的最上層；一行定義從 stdin 傳入），由使用者確認。

**設定無法使用時。** 設定無法使用時（沒有 `format: 3`、沒有 `topictree.yaml`，或沒有 owners），仍可執行的有：`status` 和 `check`，它們會指出問題所在；`help` 和 `version`；`setup claude`；安全模式下的 `sync`，它只以快轉納入遠端，並 push 已經做好的 commit；以及修復用的 `topictree checkin topictree.yaml`，由使用者確認。`identity`、`scan`、`worktree`、`sync off` 和 `sync on`，以及只讀取的 `topictree git` 指令也可以執行。其他指令都會用一行訊息拒絕。在設定可以使用之前，hook 會拒絕助手的 commit 和它的 push；使用者自己的 commit 會通過，但附上警告。設定不是有效的 YAML 時，只有寫入的指令會停下。

1. 安裝指令（見 README 的「安裝」）。
2. 在重開機後仍會保留的儲存位置上，建立一次資料庫資料夾：
   `topictree init --host <this machine's name> --remote <data repository URL> --branch <branch>`。
   - 不加 `--dir` 時，沒有任何已存資料庫使用的 `--remote`，在沒有選資料庫（`--store` 或 `TT_STORE_DIR`）時，會先 clone 到 `~/topictree`（Windows 是 `%USERPROFILE%\topictree`；不存在時會建立）裡的暫時資料夾，讀到資料庫的 `name:` 之後，再把資料夾改名為 `~/topictree/<name>`（沒有名稱的資料庫是 `main`）。同名的資料夾已經存在時，`init` 會停下，不覆蓋任何東西；clone 失敗或在改名之前被拒絕時，不會留下任何東西。被中斷的 `init` 留下的暫時資料夾，超過一小時後會由之後的 `init` 移除。`~/topictree` 本身是 git repo 或已存資料庫的資料夾時，`init` 拒絕這種放法。沒有 `--remote`、`--remote` 是已存資料庫的 remote，或已經選了資料庫時，`init` 作用在所選或相符的已存資料庫上。
   - `--dir <absolute path>` 把資料庫資料夾放到別處。資料庫應該放在專屬的上層資料夾裡，例如 `~/topictree`：TopicTree 會在資料庫資料夾旁邊放 `<store folder>.key`（資料庫資料夾的金鑰）和 `<store folder>.worktrees`（它的 worktree），不論資料夾叫什麼名稱，專屬的上層資料夾讓它們放在一起，遠離你的專案，也遠離任何助手 session 的工作目錄。
   - `--name <store name>` 為新的資料庫取名稱：`init` 寫入的 `topictree.yaml` 會有 `name: <store name>`。repo 已經有 `topictree.yaml` 時，除非 `--name` 和檔案裡的名稱相同，否則會被拒絕。`name:` 不是合格的資料庫名稱（小寫字母、數字和連字號，以字母開頭，最多 30 個字元，且不能是 `all`）時，包括加引號的空字串（`name: ""`）和 YAML 別名（`name: *a`），`init` 會說明這條規則並停下，而不是把它當成 store main。`--name`、`--dir` 或 `--cmd` 給了空值時會被拒絕並印出用法，不會當成沒給這個選項。
   - `init` 會把路徑存進 TopicTree 自己的設定檔 `<config folder>/topictree/config`（Linux 是 `~/.config` 或 `$XDG_CONFIG_HOME`；macOS 是 `~/Library/Application Support`；Windows 是 `%AppData%`），放在以資料庫自己的名稱（設定裡的 `name:`）命名的區段 `[store "<name>"]`；設定沒有取名稱的資料庫放在 `[store "main"]`，這樣的資料庫稱為 store main（見下方「TopicTree 的設定檔」與「一台機器上的多個資料庫」）。之後每次呼叫都從那裡讀，`topictree status` 會說明路徑從哪裡來（`from [store "main"] in <設定檔>`）。之後對另一個資料夾執行 `init` 時，會以它自己的名稱把它加在第一個旁邊；只有在存下的同名資料庫的資料夾已經不再是資料庫資料夾時，才會取代它，並說明這一點。
   - 主機名稱由小寫字母、數字和連字號組成；它會寫進在這裡寫入的每一筆紀錄的 id。
   - 分支是這個資料庫的機器寫入的那個分支，即設定的分支。
   - 在還沒有 `topictree.yaml` 的 repo 裡，`init` 會寫一份並 push：至少要給一次 `--owner <e-mail>`（每位會手動 commit 到資料庫的人的 commit e-mail）；找不到這台機器的時區時再加 `--timezone <zone>`。在已經有這個檔的 repo 裡，這兩個選項都會被拒絕：設定只能在使用者確認後變更。
   - `init` 會在資料庫資料夾的 hook 資料夾裝上 TopicTree 的 hook 呼叫行（`pre-commit` 和 `pre-push`）。如果資料庫在那裡已有自己的 hook 檔，或那個資料夾受版本控制、或與其他 repo 共用，它什麼都不寫，而是印出應透過資料庫自己的 hook 來源加入的確切內容。它從不設定 `core.hooksPath`，也不在資料庫資料夾裡寫入任何 git 身分。
   - 它會檢查 push 能否在不跳提示的情況下完成。在既有的資料庫資料夾上再執行時，除非 `--branch` 指定了別的分支，否則保留它原本的分支。
   - 在資料庫資料夾的路徑上，它接受新的或空的資料夾。那裡已經有一個不是 `init` 設定的 clone 時，只有在 `--remote` 寫明它的遠端時才會接手，這樣打錯路徑也不會把別的專案的 clone 變成資料庫。
   - 新 clone 從第一次 checkout 就使用 `core.autocrlf=false` 和 `core.eol=lf`，讓資料庫資料夾保留 LF 換行，即使 Git 的使用者或系統設定啟用了換行轉換。Git 仍會遵循個別路徑的 `eol` 屬性。
3. 資料庫資料夾的憑證：
   - **在 GitHub 上**，資料庫資料夾可以有自己的金鑰：`topictree setup key`（需要 OpenSSH 的 `ssh` 和 `ssh-keygen`）。它在資料庫資料夾旁邊產生一把 SSH 金鑰（`<store folder>.key/`，不在任何 repo 裡），印出公鑰和要加入公鑰的 repo 頁面，並以 exit 3 停下，直到 GitHub 接受這把金鑰為止。請手動在那個頁面加入一次，作為勾選「Allow write access」的 deploy key，然後再執行同一個指令：它會檢查這把金鑰能讀也能寫，確認後才讓資料庫資料夾改用它。在那之前，資料庫資料夾保留原本的憑證。GitHub 公布的主機金鑰已內建，而這把金鑰使用的 ssh 指令不讀取使用者自己的任何 ssh 設定。任何 session 都不會讀取或印出這把金鑰。
   - **在 GitLab 或其他主機上**，資料庫資料夾用機器已有的 git 登入來 fetch 和 push；`setup key` 在那裡會拒絕並說明原因。
4. `topictree pr` 要用到主機的命令列工具。工具的位置只由使用者在環境變數或 TopicTree 的設定檔裡設定，所以 `topictree` 指令的任何選項都無法決定 TopicTree 要執行哪個程式。其他功能都不需要這個工具。
   - 在 GitHub 上的資料庫（資料庫的 `host` 設定是 `github`，或沒寫）：從 PATH 找 `gh`，或用 `TOPICTREE_GH`（設定檔 `[pr]` 區段的 `gh`）指定的位置；gh 把登入資料放在別處時，用 `TOPICTREE_GH_CONFIG`（`[pr]` 的 `gh_config`）指定 gh 的設定資料夾。只有在資料庫的遠端在 github.com，或 `topictree.yaml` 寫了 `host: github` 時，`init` 才會回報找到 `gh` 的位置（或找不到）；在其他主機上、且沒寫 `host` 的資料庫，不會有 `gh` 這一行。
   - 在 GitLab 上的資料庫（`topictree.yaml` 裡寫 `host: gitlab`）：從 PATH 以 `glab` 這個名稱找 `glab` 或相容於 glab 的指令，或用 `TOPICTREE_GLAB`（`[pr]` 的 `glab`）指定的位置；`TOPICTREE_GLAB_CONFIG`（`[pr]` 的 `glab_config`）指定 glab 的設定資料夾。`TOPICTREE_GLAB_CREATE`（`[pr]` 的 `glab_create`）放要額外傳給該工具 `mr create` 的選項，給需要 glab 沒有的選項的相容指令使用。**這裡寫的內容會原封不動傳給 `mr create`，排在 TopicTree 自己的選項之前**：指定別的專案、或讓 merge request 自動合併的選項都會真的生效，所以只寫那個工具需要的東西。用 glab 時請留空。TopicTree 會呼叫 `mr list --target-branch <branch>`、`mr create`、`mr view <n>` 和 `mr view <n> -F json`，可據此檢查你的 `glab` 是否接受它們。
   - 工具自己保管它的登入。在 GitLab 上的資料庫，工具從資料庫資料夾的遠端讀取專案，所以資料庫資料夾除了 `origin` 還有別的遠端時，`topictree pr` 會停下。
5. 把資料庫資料夾放在沒有 session 工作的地方：任何助手 session 的工作目錄（主要的，或用 `--add-dir` 加入的）都不能是資料庫資料夾、位於資料庫資料夾裡面或包含資料庫資料夾。資料 repo README 的「Where a machine's TopicTree folder goes」說明資料庫資料夾該放在哪裡；在助手的 shell 裡呼叫 `topictree` 時，工作目錄與資料庫資料夾重疊就會發出警告。資料庫資料夾的 worktree 放在它旁邊的 `<store folder>.worktrees/`，金鑰放在 `<store folder>.key/`。

需要設定 `TOPICTREE_JOB` 或 `TOPICTREE_LOCK_WAIT` 的 job 或腳本，要在啟動前就在自己的環境裡設好。

**Commit 名稱。** TopicTree 以資料庫的 `author` 名義 commit；資料庫沒有設定時，以 `TopicTree <host> <<host>@topictree.invalid>` 名義。在 Claude Code 裡，`topictree identity <name>` 為目前使用的設定資料夾（`CLAUDE_CONFIG_DIR`，或 `~/.claude`；這個資料夾必須已經存在）取一個專屬的名稱，由 1 到 40 個小寫字母、數字和連字號組成，以字母開頭：TopicTree 在它的 session 裡做的 commit 會帶有 `<name> <<name>@topictree.invalid>`，這樣就能分辨每個帳號的寫入。`topictree identity` 印出這個名稱，`--remove` 把它拿掉。名稱存在 TopicTree 設定檔的 `[identity]` 區段，寫成一行 `<設定資料夾> = <name>`（例如 `/Users/you/.claude = claude-mac`）；資料夾以解析完符號連結後的路徑寫入。
由助手執行時（在助手的 shell、job 或替它執行的指令裡），`topictree git -w <worktree> commit` 的 commit，以及在那裡 `merge`、`pull` 或完成合併時的 merge commit，作者與 committer 都是 `<name> <<name>@assistant.topictree.invalid>`，而不是 git 本身的身分：`<name>` 是設定資料夾的名稱；沒有名稱時是 `assistant-<host>`。它們的 hook 看到的也是同一個身分；不論 git 的簽署設定為何，這些 commit 都不簽署，因為那裡的金鑰是使用者的。檢查在 commit 時、在 `check -w` 裡和 push 時，都把這種 commit 當成助手的 commit。`assistant.topictree.invalid` 這個網域是保留的：`owners` 項目或 `author.email` 用了這個網域，就是 `check` 會回報的問題，寫入指令會停下，這個項目也不會被採用。不是助手執行時，worktree 的 commit 仍用 git 本身的身分。

### TopicTree 的設定檔

設定檔屬於這台機器：它從不同步，固定放在 `<config folder>/topictree/config`。沒有任何 TopicTree 的設定或環境變數可以搬動它；由系統自己的設定資料夾（如上所述，Linux 是 `$XDG_CONFIG_HOME`）決定它在哪裡。它是純文字，可以直接閱讀和手動編輯。`[...]` 這樣的一行開始一個區段，以 `#` 開頭的一行是註解，其他每一行都是 `key = value`（`=` 之後的整行內容，去掉前後空白；不加引號）。整台機器的設定放在最前面，接著每個資料庫一個區段，然後是 `topictree pr`、`topictree identity` 和使用紀錄的區段。範例（路徑與名稱為虛構）：

```
primary = work

[store "work"]
folder = /Users/you/topictree/work
command = tw
confirm_commands = on

[store "main"]
folder = /Users/you/topictree/main
confirm_commands = on

[pr]
gh = /opt/homebrew/bin/gh

[identity]
/Users/you/.claude = Your Name

[log]
usage = off
```

- 資料庫的區段記錄資料庫資料夾（`folder`）、它的短指令（`command`，見下方「一台機器上的多個資料庫」）和 `confirm_commands`；`init` 為新資料庫寫入 `on`，之後保留原值；例外是這次執行之前該資料夾裡沒有資料庫（`init` 剛複製的、空資料夾、或 `init` 還沒設定過的複製），不論路徑是已存的那個、用 `--dir` 給的新路徑，或是接手已存但不再是資料庫資料夾的路徑，以及區段沒有 `folder` 行（手寫的區段，`init` 會接手）時：區段會重新寫成 `on`（原本是其他值時會說明），只保留它的短指令（區段裡的註解行會一併移除）；手動改成 `off` 會在這台機器上關閉這個資料庫的資料庫指令確認（見下方「誰會被詢問，以及使用哪份檔案」）。`topictree.yaml` 沒有 `name:` 的資料庫就是 store main：`[store "main"]`、`--store main`，`init` 對它執行過後短指令是 `ttm`。一台機器只有一個 store main，所以第二個沒有名稱的資料庫會被拒絕；有名稱的資料庫可以放在它旁邊。
- 寫了兩次的區段當成一個區段讀；寫了兩次的鍵取最後一個值，執行時會在標準錯誤說明。一個資料庫寫了兩個不同的 `folder` 時會被拒絕，直到刪掉其中一行；TopicTree 自己寫入其他設定時，兩行都會保留。
- TopicTree 不認得的鍵會保留在 `[unknown]` 區段，絕不丟棄。

**TopicTree 0.13 以前的設定檔。** 這些版本寫的是沒有區段的 `key=value` 行（`store_dir=<path>`、`store.<name>=<path>`、`cmd.<name>=<word>`、`primary=<name>`、`commit_name:<folder>=<name>`、`gh=<path>` 和其他 `pr` 的鍵）。每個指令都照原樣讀這種檔案：`store_dir` 就是 store main。這時 `topictree status` 會指出資料夾路徑來自哪個舊的鍵（`from store_dir in <設定檔>, read as [store "main"]`）。第一個寫入設定檔的指令（`init`、`setup claude`、`identity`、`deinit`；安裝程式會執行 `setup claude`，Claude Code 已有 TopicTree 的設定時 `upgrade` 也會）會轉換它；`setup claude --check` 什麼都不寫，只說明這個檔案會被轉換。轉換時先把舊檔案複製到設定檔旁邊的 `backups/config-before-0.14.0`（第二份加上 `-2`，依此類推；絕不覆寫），再寫入區段，把使用者的註解行保留在最上面，並說明這件事。無法安全轉換時，什麼都不寫，舊檔案照常可用，每次執行都會在標準錯誤說明原因。0.13 版之後再加進已轉換檔案的行（回退後的 `store.<name>=`、`cmd.<name>=`）會照舊有的意思讀取，並在下次寫入時移進它們的區段。

**回到 0.13。** 0.13 版在有區段的檔案裡找不到資料庫。`topictree upgrade --version 0.13.<z>` 會在安裝該版本之前，先把檔案寫成舊格式（見下方「升級」）。用其他方式回去時，把 `backups/config-before-0.14.0` 還原成設定檔，再手動重做之後的變更（加入的資料庫、用 `identity` 存的名稱）。

**資料庫資料夾放在哪裡。** 給資料庫一個專用的上層資料夾，例如 `~/topictree/`，每個資料庫資料夾以名稱放在裡面（`~/topictree/<name>`）：`<store folder>.worktrees/` 和 `<store folder>.key/` 兩個資料夾放在它旁邊，所以它們會在一起、在其他專案之外，助理對話的工作目錄也不會碰巧包含它們。這個上層資料夾不要放在其他 repository 裡。放設定資料夾的 dotfiles repository 應忽略設定檔旁邊的 `backups/` 資料夾：裡面是設定檔的舊副本。設定檔是指向這種 repository 的符號連結時，它會保持是連結：TopicTree 寫入它指向的檔案。

### 離線安裝

在可以連網的機器上，從 Release 頁面下載，或執行 `gh release download --pattern 'topictree-*' --pattern SHA256SUMS --dir release`。把 `install.sh`（它不是 Release 的檔案：從 `https://kitsprout.github.io/topictree/install.sh` 取得，要指定版本則用 `https://raw.githubusercontent.com/KitSprout/topictree/v<version>/install.sh`）、符合離線機器系統與架構的執行檔，以及同一個 Release 的 `SHA256SUMS` 帶過去。將執行檔與檢查碼檔放在同一個資料夾，再執行下面的指令。[Releases](https://github.com/KitSprout/topictree/releases)

```sh
sh install.sh --from ./release
```

安裝程式會先用 `SHA256SUMS` 驗證執行檔，再替換原有的檔案。預設裝到 `~/.local/bin`，可用 `--dir <folder>` 指定其他位置。在 Windows 上請用 Git Bash 執行。

## 一台機器上的多個資料庫

一台機器可以放好幾個資料庫，每個資料庫有自己的資料庫資料夾，例如一個個人資料庫和一個家庭資料庫。每個資料庫在自己的 `topictree.yaml` 裡為自己取名稱：`name: <name>`（小寫字母、數字和連字號，以字母開頭，最多 30 個字元，且不能是 `all`），這樣它在每台機器上都是同一個名稱；它的 `about` 幾行說明它放什麼。

- `topictree init …` 會把資料庫以 `[store "<name>"]` 存進 TopicTree 的設定檔，放在已經存下的資料庫旁邊；設定沒有取名稱的資料庫是 store main。不加 `--dir` 時，新 clone 的資料夾是 `~/topictree/<name>`，對已存下或已選的資料庫執行 `init`，則作用在為它存下的資料夾。一個名稱或一個資料夾只存一次，所以 store main 旁邊的第二個沒有名稱的資料庫會被拒絕；`init` 絕不會把已存下的資料庫從設定檔裡拿掉：它會在變更任何東西之前拒絕，並說明接下來怎麼做。只有資料夾已經不再是資料庫資料夾的已存資料庫才會被取代，`init` 也會說明這一點。
- 資料庫的名稱可以改變：之後在 `topictree.yaml` 加上、修改或拿掉 `name:`。資料夾不會改名。`topictree status` 會指出這件事（`store main's topictree.yaml now names it home; topictree init --store main --host <host> renames it here (the folder stays where it is).`），對這個資料庫再執行一次 `init` 就會把它的區段改名：資料夾和 `confirm_commands` 不變，`primary` 跟著改，由舊名稱產生的短指令（`ttm`）換成新名稱的（`tth`）；用 `--cmd` 選的短指令會保留。新名稱已被另一個已存資料庫使用時會被拒絕。無法讀取的 `topictree.yaml`（不是有效的 YAML、不是一般檔案、最上層不是 `key: value` 設定、是空的或只有註解，或沒有 `format: 3`）讀不出名稱。在名稱有影響的地方，`init` 會拒絕並指出問題，在檔案修正之前什麼都不改（沒有 `format: 3` 的資料庫要在 TopicTree 之外轉換）。名稱有影響的情況是：已存的資料庫、沒有 `--dir`（資料夾以資料庫名稱命名），以及給了 `--name` 時。尚未存過、以 `--dir` 指定資料夾的資料庫，會以 store main 設定，讓 `topictree check` 指出問題，再用 `topictree checkin topictree.yaml` 修復。
- 其中一個資料庫是主要資料庫：沒有指名資料庫的指令就在它裡面執行。`topictree init … --primary` 將資料庫設為主要資料庫（設定檔裡的 `primary = <name>`），store main 也可以。機器上只有一個資料庫時，預設使用它。有兩個以上的資料庫卻沒有主要資料庫時，沒有指名資料庫的指令會被拒絕。
- 每個資料庫都有一個短指令，是 `init` 在程式旁邊建立的、指向 `topictree` 的連結：`tt` 加上資料庫名稱的第一個字母（`home` 是 `tth`，`personal` 是 `ttp`，store main 是 `ttm`），或是 `--cmd <word>` 指定的字。`tth <command> …` 會為指令選定資料庫 `home`，和 `topictree <command> … --store home` 一樣，而 `tt` 用於主要資料庫或唯一的資料庫。`backup`、`usage` 和 `upgrade` 作用在整台機器上，不論怎麼呼叫：它們不接受 `--store`，`topictree backup --store home` 會被拒絕。舊版存下的 store main 保留它的 `tt`，下次 `init` 對它執行時再取得 `ttm`。可以在已初始化的資料庫重新執行 `topictree init --dir <folder> --host <name>`，重建遺失的短指令。顯示中的資料庫的短指令遺失、被別的檔案佔用、是指向別處的連結，從 PATH 執行到另一個同名程式、是另一個版本的 TopicTree（更新後仍指向舊程式的硬連結），或建立在 PATH 沒有包含的資料夾時（會指出要加入 PATH 的資料夾，或說明改用 `topictree`），`status` 會印出一行說明，並附上該怎麼做：這個重新執行的指令，或在 PATH 上另一個程式已用了這個字時改用 `--cmd <word>`。另一個資料庫、那裡已有的檔案，或 PATH 上另一個程式已經使用的字會被拒絕；但對一個已存、卻還沒存下短指令的資料庫（舊版存下的 store main）再次執行 `init` 且沒有給 `--cmd` 時，預設的字已被佔用就不建立，`init` 繼續執行並說明原因（`note: store main's short command would be ttm, and …; init makes none (choose one with --cmd <word>).`）。已存下短指令的資料庫，在 PATH 上另一個程式蓋住該字、或連結不見時，仍保留該字：`init` 不建立連結並說明（`note: store main keeps its short command ttm, and … on the PATH is another program, so ttm runs that one; init makes no link (choose another with --cmd <word>).`），`status` 對被這類程式蓋住的另一版 TopicTree 也說同樣的話。`setup claude` 會為 PATH 上指向 TopicTree 的短指令加入權限項目。它會允許 `Bash(tth *)` 等項目，並在 `topictree` 會詢問時同樣詢問。在 Windows 上，建立符號連結需要開發人員模式或多數使用者沒有的權限，所以 `init` 能建立符號連結時就建立符號連結，否則建立硬連結；程式被替換後，硬連結仍指向舊程式。`topictree upgrade` 會換新它留在舊程式上的短指令，同樣能建立符號連結時就用符號連結；用其他方式替換程式後，再執行一次 `init`，它會換新留在另一版 TopicTree 上的短指令（把舊檔案移到一旁、建立新連結、再刪除舊檔案；若 Windows 仍開著舊檔案，之後的 `init` 會刪除它）。`topictree upgrade` 在 Windows 上移到一旁的舊程式（`topictree.exe.old`），等到沒有任何程式在執行它，下一次 `upgrade` 或 `status` 就會刪除它。
- 在指令名稱之後加 `--store <name>` 指名資料庫：`topictree add note --topic boiler --store home`。放在指令名稱之前會被拒絕，這樣比對指令名稱的權限項目總是看得到這個指令。`--store all` 會在每個資料庫裡依序執行一個讀取指令（`now`、`log`、`find`、`topic list`、`settings`、`check`、`status`）。每個資料庫的輸出先空一行，再印出 `store <name>  <folder>` 標題，主要資料庫的資料夾前會加上 `[primary]`。寫入或 `--json` 只指名一個資料庫。
- 有兩個以上的資料庫時，寫入的最後一句會說明寫進了哪個資料庫，TopicTree 印出的每個指令都帶有 `--store <name>`，提案也會記住它是在哪個資料庫裡建立的：在別的資料庫執行 `confirm`、`discard` 或 `status <id>`，會說明是哪個資料庫存著它。`topictree status` 會說明它顯示的是哪個資料庫，以及這台機器上的其他資料庫。因為資料庫缺少某個主題、頁面種類或 id 而拒絕時，會說明是哪個資料庫有它，附上它的 `--store`，並且不建議在這個資料庫 `topic add`。
- 資料庫把給助手的規則放在自己 repository 的一個檔案裡，由 `topictree.yaml` 的 `rules: <path>` 指定（一個短檔案：最多約 200 行）。修改這個檔案需要使用者確認，就像修改設定一樣。`topictree rules --store <name>` 會印出這個資料庫的 `about` 幾行，以及資料庫資料夾目前 commit 上的規則；它不 fetch，而且一定以 0 結束，印不出來時會說明原因。
- 在 Claude Code 的 session 裡（有設定 `CLAUDE_CODE_SESSION_ID`），寫入一個有規則檔的資料庫會被拒絕，直到這個 session 看過這些規則在寫入所依據的 commit 上的樣子為止，透過 `topictree rules`。拒絕的訊息會印出這些規則，之後就算看過了，可以重做這次寫入。session 之外的呼叫（腳本、排程 job、終端機）不受限制，使用者的 `confirm` 也不受限制。subagent 與呼叫它的 session 共用同一個 session。
- 存錯資料庫的紀錄，TopicTree 不會搬移。資料庫設定寫了 `remove_records: true` 時，`topictree repair <id> --remove` 會移除它，成為使用者確認的提案（git 歷史仍保留它）；沒有這個設定時，沒有任何 TopicTree 指令會移除有效的紀錄，只有使用者自己的 commit 可以。
- 每個資料庫資料夾有自己的鎖、同步狀態、提案和 worktree，所以寫入一個資料庫，既不會等待也不會碰到另一個。

## 搭配 Claude Code

`topictree setup claude` 為機器上存下的所有資料庫安裝個人 skill 並加入權限項目。請先啟動 Claude Code 一次，建立它的設定資料夾（`CLAUDE_CONFIG_DIR` 或 `~/.claude`）。在終端機執行 `init` 時，它會詢問是否一併設定。助手執行 `init` 時，會印出要由使用者核准的設定指令。`init` 會說明是哪一種情況：Claude Code 還沒為 TopicTree 設定；缺少權限項目，並說明數量（和 `status` 不同，這裡缺少的 `allow` 也算）；只有 skill 不同；或讀不到 `settings.json`，並說明原因，這時不會詢問是否設定。不需要安裝 plugin。助手 session 做的寫入會帶上那個 session 的標記（commit 裡的 `Session:` 一行；`log` 會顯示）。

- 只有一個資料庫時，`skills/topictree/` 放共用的核心說明、該資料庫的政策，以及連到各政策檔的情境表。有多個資料庫時，核心說明放在 `skills/topictree/`，各資料庫的描述、政策與情境表分別放在 `skills/topictree-<name>/`。
- Setup 會印出每個 skill 資料夾的完整路徑，標示新安裝的資料夾或 TopicTree 的版本變動，並逐一列出新增、修改、移除及保留的檔案。有範本或資料庫檔案作為來源時，也會一併列出。移除資料夾時會說明原因，未變更的 skill 則各列一行。
- `setup claude --check` 預覽同樣的 skill 與權限變更，不會寫入任何檔案，設定檔也一樣：0.13 以前的設定檔保持原樣，預覽會說明這件事。`setup claude --skills` 更新 skill，逐一列出待更新的權限項目，並提示執行 `topictree setup claude` 套用。安裝程式替換執行檔後，若 Claude Code 的資料夾存在，會執行只更新 skill 的設定並印出結果；否則會說明並略過。若這個設定失敗（它需要一個資料庫），安裝程式會說明、保留新的程式，且仍以 0 結束；請在資料庫設定好後執行 `topictree setup claude`。手動替換執行檔後，請執行 `topictree setup claude`。
- `status` 用安裝時寫入的 `.sources` 清單判斷 skill 是否需要重新設定。setup 保持原樣的 TopicTree skill 資料夾（名稱是 setup 使用的名稱，但不是 TopicTree 寫的，或是較新的 TopicTree 寫的）會連同原因一併指出。資料庫政策變更後，各機器在執行 setup 時更新。含有資料庫部分的 skill 會寫明這些部分來自哪個資料庫資料夾，以及 setup 從那裡安裝的檔案，讓助手到那裡修改，而不是改已安裝的 skill。check in 一個 setup 會從資料庫 skill 資料夾安裝的檔案後，最後會提醒執行 `topictree setup claude`；check in 的 `topictree.yaml` 若改了 `skills:`、`skill:` 或 `rules:`，也一樣。只要 Claude Code 的 `settings.json` 裡有任何 TopicTree 的權限項目，`status` 也會計算缺少的 `deny` 與 `ask` 項目（缺少 `allow` 不計）並提醒；`topictree setup claude` 會補上。檔案無法讀取或判斷時，改顯示 `unknown`。
- Skill 的描述只寫何時使用。只有一個資料庫時，描述先放該資料庫的 `description.md`，再接核心的觸發句。沒有 `description.md` 時，先放核心的觸發句，再接政策範本的觸發句；`description.md` 即使是空的，也會取代範本的觸發句。有多個資料庫時，各資料庫的 skill 寫上資料庫名稱和它的 `description.md`，沒有時用範本的觸發句。每個資料庫共通的規則列在核心說明的開頭附近，`topictree settings` 也會印出。
- Claude Code 在每個 session 開始時列出 skill 描述。描述（連同 `when_to_use`）超過 1,024 個字元時，setup 會提醒，並印出超出的文字；`<` 和 `>` 依 Claude Code 顯示的 `&lt;`、`&gt;` 計算。資料庫自己的 skill（`skill: own`）和完整的額外 skill 照原樣安裝，只會收到這個提醒。設定完成後，開啟新的 session 來使用已安裝的 skill。
- Setup 在 `settings.json` 的 `permissions` 清單裡加入下列項目：
  - allow `Bash(topictree *)`，以及資料庫資料夾和它的 worktree 資料夾的 `Read`、`Edit`：`topictree` 執行時、讀取和修改這個資料夾時都不跳提示；
  - ask `Bash(topictree confirm *)`、`Bash(topictree init *)`、`Bash(topictree setup *)`、`Bash(topictree identity *)` 和 `Bash(topictree deinit *)`：確認，以及每一個會變更這台機器設定的指令，只要單獨寫成一個指令，每次都會詢問使用者（第一次設定時還沒有任何項目，由 Claude Code 自己的權限模式判斷）；
  - ask `Edit(<本機 commands.yaml 的絕對路徑>)`，適用於[編輯本機指令檔](#編輯指令檔)；
  - ask `Edit(<TopicTree 設定檔的絕對路徑>)`：Claude Code 的編輯工具不經使用者同意，不會修改設定檔；
  - ask `Edit(<chat.yaml 的絕對路徑>)`：它的 `run:` 指定 `topictree chat` 啟動的程式，所以 Claude Code 的編輯工具不經使用者同意，不會修改它；
  - ask `Bash(topictree upgrade --finish)` 和 `Bash(topictree upgrade --finish *)`：完成升級的那次執行可能會跑 `setup claude`，所以它和 `setup` 一樣會詢問（`topictree upgrade` 自己啟動它，不經過 Claude Code）；
  - deny 金鑰資料夾的 `Read` 和 `Edit`；
  - deny `Edit` 資料庫資料夾的 git 資料夾，以及每個 worktree 的 `.git`：git 設定、hook、確認紀錄和掃描結果，Claude Code 的編輯工具一律不修改（在預設的權限模式下，Claude Code 本身對 `.git` 底下的任何修改也會先詢問）；
  - deny `Edit` 設定資料夾裡 TopicTree 的 `proposals` 資料夾；
  - deny 設定資料夾裡 `upgrade-token` 的 `Read` 和 `Edit`：這是讓新程式完成升級的一次性 token；
  - deny `Edit` 程式檔（`topictree` 或 `topictree.exe`）以及短指令的連結（`tt` 和每個資料庫的短指令，不論是否已建立；那裡不是 TopicTree 的檔案，例如保留下來的字底下你自己的腳本，仍由你自由修改）：Claude Code 的編輯工具絕不修改以 TopicTree 身分執行的檔案。

  Setup 會逐一印出新增的權限項目，以及設定檔的完整路徑。已存在的項目不會重複加入。如果 `settings.json` 是連結，改的是連結指向的檔案，連結本身不動。setup 用不了的 skill 檔不會讓權限項目加不進去：setup 照樣加入，再說明哪個 skill 檔用不了，並以結束碼 1 結束。修改既有檔案前，setup 會先備份到 `settings.json.topictree-backup-<date>-<time>`。要還原權限，移除印出的項目或還原備份。如果設定檔是 setup 新建的，輸出會說明如何復原。新增或搬移資料庫、`status` 提示 skill 過期、`status` 說 Claude Code 缺少拒絕或詢問項目、安裝程式提示權限需要更新，或更新後新增了項目（Release 說明會指出是哪些更新）時，請再執行 setup。

允許規則只涵蓋單獨執行的 `topictree`：前面設了變數的呼叫（`NAME=value topictree …`），或與其他指令串在一起的呼叫，在預設權限模式下都會交給使用者確認。這些規則作用於 Claude Code 自己的工具，不作用於 git 或其他程式：寫入 `proposals` 資料夾或 token 檔的 shell 指令不會被它們擋下。手動修改不能碰的地方（只能新增的紀錄資料夾裡的紀錄、隱藏檔、排除的路徑），由 `topictree checkin` 和 commit 檢查擋下；清單檔的修改會變成提案。

### 資料庫政策與其他 skill

資料庫的 `skills/` 資料夾由資料庫管理，也可在 `topictree.yaml` 用 `skills:` 指定路徑。內建政策範本有 `decisions`、`notes-tasks`、`topics` 與 `topic-pages`。資料庫裡同名的檔案優先。新增政策檔時，第一行寫 `when: <情境>`，就會在情境表多一列。資料庫的描述放在 `description.md`，以「Use when…」句子寫明何時該使用這個 skill。它會取代範本的觸發句，所以請把想保留的觸發句寫進去；setup 會印出被取代的文字。現行規則仍放在 `rules:` 指定的檔案。

- `topictree skill list` 會列出範本、使用情境，以及資料庫副本所依據的基準。
- `topictree skill copy <template>` 建立帶有版本標記的副本，並將原始範本存到 `skills/base/`。請一併 check in 這兩個檔案。沒有標記的副本仍會用作資料庫政策，setup 和 status 會提示其基準未知。
- Setup 提示範本有更新時，執行 `topictree skill diff <template>`，查看存下的基準和你的副本與內建範本各有哪些差異。修改副本後，用 `topictree skill rebase <template>` 更新標記和基準。它會保留你的修改，也可以為既有副本加上第一個標記。請一併 check in 副本與基準。若存下的基準比目前的執行檔更新，請先升級執行檔，再查看差異。

其他 skill 放在各自有 `SKILL.md` 的子資料夾裡。只有一個資料庫時，安裝名稱沿用資料夾名稱。有多個資料庫時，安裝名稱以資料庫名稱加上連字號開頭。`base`、`topictree` 和 `topictree-*` 是保留名稱。Setup 將範本的基準保留在資料庫中。要用完整的自訂 skill，請設定 `skill: own`，並把它的 `SKILL.md` 與支援檔案放在資料庫的 skill 資料夾。Setup 會安裝這個 skill，取代該資料庫原本組裝的 skill。

**升級手動修改過的個人 skill。** 手動固定的舊 skill 的 `VERSION` 可能只寫了版本號，或寫的是較新的執行檔版本。如果 setup 或 status 提示有這種 skill，對每個改過的內建範本執行 `topictree skill copy`，把改動移到副本裡。將其他政策檔移入資料庫的 skill 資料夾並加上 `when:` 行，也可以用 `skill: own` 安裝完整的自訂 skill。如果資料庫已有移過去的政策，便可略過複製。將訊息指出的舊資料夾移到一旁，再執行 `topictree setup claude`。若有其他方式安裝、setup 無法替換的資料夾，也會列出。替換受管理的 skill 時，setup 會保留並列出 `.sources` 清單未記錄的本機檔案。如果新檔案會覆蓋其中之一，請先將該本機檔案移到一旁，再執行 setup。

在 `topictree.yaml` 設定 `reminders: {topic_page: false}`，即可關閉寫入紀錄後的主題頁提醒。`topictree settings` 會顯示與 `skills: skills`、`skill: shared` 和 `reminders: {topic_page: true}` 這些預設值不同的設定。

### 開啟對話

`topictree chat [<參數>…]` 在你指定的資料夾啟動助手程式，開新終端機時就不必在家目錄開對話。資料夾和程式寫在 `chat.yaml`，放在 TopicTree 設定檔旁（macOS 是 `~/Library/Application Support/topictree/`，Linux 是 `~/.config/topictree/`，Windows 是 `%AppData%\topictree\`）：

```yaml
dir: ~/notes        # 絕對路徑，或以 ~/ 開頭
run: [claude]       # 程式與固定放在前面的參數
```

`chat` 後面的參數全部原樣交給程式：`topictree chat -c` 就是在那個資料夾執行 `claude -c`，`tt chat -c` 也一樣。程式名稱含路徑分隔符號時，相對於 `dir` 解讀；以 `~/` 開頭時，從家目錄解讀；否則在 `PATH` 上尋找。在 Windows 上，`.cmd` 或 `.bat` 程式經由 `cmd.exe` 執行，含有 `&`、`%` 或 `^` 的參數可能被改變。chat 不需要資料庫，結束時沿用程式的結束碼。

- 在助手的 shell（Claude Code、Codex，以及 TopicTree 認得的其他 agent）、自訂指令和 job 裡執行 chat 會被拒絕。
- `dir` 是這台機器的資料庫資料夾、位在其中或包含其中之一時也會被拒絕：設定檔替資料庫寫下的每個資料夾都算，包括寫了兩行 `folder` 的資料庫的兩個資料夾，以及舊格式檔案裡與 `store.main` 不同而保留下來的 `store_dir`。這項檢查只涵蓋開始的資料夾；程式自己的選項仍可指定其他資料夾。
- TopicTree 描述當前呼叫的變數（例如 `TOPICTREE_DEPTH`、`TOPICTREE_STORE_DIR` 和 `TOPICTREE_CONFIRMED`）不會傳給程式，所以在對話裡可以正常使用 `topictree confirm`。git 的位置變數（`GIT_DIR`、`GIT_WORK_TREE`、`GIT_INDEX_FILE`、`GIT_OBJECT_DIRECTORY`、`GIT_ALTERNATE_OBJECT_DIRECTORIES`、`GIT_COMMON_DIR`、`GIT_NAMESPACE` 和 `GIT_PREFIX`）同樣不會傳入，對話裡的 git 會依所在資料夾找到自己的儲存庫。你自己的設定（例如 `TOPICTREE_LOCK_WAIT` 和 `GIT_SSH_COMMAND`）會照常傳入。
- 名為 `chat` 的自訂指令會被回報為內建指令名稱。

## 資料庫裡有什麼

- 最上層資料夾的 `topictree.yaml`：資料庫的設定（`format: 3`、擁有者、時區、內文語言、這個資料庫的用途、主題樹、欄位、頁面種類、狀態、路徑、同步模式、主機）。`topictree settings` 印出資料庫宣告的內容，以及每個資料夾的規則從哪裡來。
- 什麼該放進資料庫、什麼不該放，由資料庫自己說明：寫在設定的 `about` 底下幾行，`topictree settings` 會最先印出。topictree 內建給助手的文字對每個資料庫都相同，不提任何資料庫的內容。
- **依種類區分的資料夾。** `paths` 底下的每一項為一個資料夾指定種類、寫入模式和路由。內建的種類：
  - `record`：決定、筆記、修正、重新歸檔、主題紀錄和頁面的 check-in，每筆一個檔，依日期歸檔，只能新增：後來的紀錄修正先前的紀錄。決定的內文最後要有 `## Words`（使用者的原話）、`## Premises` 和 `## Overrides`（`topictree help add decision` 顯示寫法；規則見[資料格式](../template/docs/topictree-format.zh-TW.md)）；
  - `page`：主題頁，每個主題最多一個，只記錄現在的狀況；
  - `list`：主題樹的封閉值，以及每個清單欄位的值，各一個 Markdown 檔（`owner.md` 放任務可以等待的人）；
  - `task`：任務頁，每頁有一個狀態、條目和核取方塊（見下面的「任務」）；
  - `asset`：依路徑接受的一般檔案（附件）；
  - `excluded`：TopicTree 從不讀取也從不寫入。
  資料庫可以在 `kinds` 底下加入自己的頁面種類（每日頁、裝置頁、專案頁），各放在自己的資料夾，並有各自的條目段落和核取方塊段落。
- **寫入模式**，每個資料夾各自設定：`edit`（任何變更）；`append`（加在檔案內文末尾的文字會寫入，其他任何變更都會變成由使用者確認的提案）；`add-only`（只能新增檔案）；`frozen`（手動修改檔案內文會變成提案，TopicTree 自己寫進內文的內容會被拒絕，frontmatter 可以變）。紀錄資料夾預設只能新增，除非它那一項設了 `write: edit`：這時紀錄可以手動修改並 check in，但它的 `id`、`time`、`kind`、`host` 和指向維持不變，而決定的 `## Words` 只能由使用者自己的 commit 修改。
- `topictree settings` 的 **Folders** 表格列出各資料夾實際採用的種類、寫入模式和路由，並標明沿用的上層規則或 `default_route`。`record` 種類的預設寫入模式是 `add-only`，其他種類則是 `edit`。沒有設定資料夾路由或 `default_route` 時，通常採用 `main`。清單檔的變更採用 `ask` 或更嚴格的路由。未設定路由的排除路徑會拒絕寫入。
- 沒有任何一項涵蓋到的東西（README、文件）都屬於資料庫自己：TopicTree 不檢查它們的內容，只依路徑接受，套用下面的路由。

[格式說明](../template/docs/topictree-format.zh-TW.md)在資料庫裡是 `docs/topictree-format.zh-TW.md`，完整說明格式和手動讀寫資料的方法；[資料庫的 README](../template/README.zh-TW.md) 會連結到它。TopicTree 的外洩警示會指向這份 README 的 Procedures 一節。那一節連結到使用 git 維護的程序，包括如何從歷史中移除外洩資料，以及如何在分支改寫後重設資料庫資料夾。

## 指令

`topictree help` 依類別列出內建指令，最後附上所選資料庫的自訂指令摘要。`topictree help <command>` 在 Usage 下列出完整寫法，並說明標準輸入、Options 和 Examples，最後附上該指令所屬類型（讀取、寫入、`check` 與 `scan`、設定、`chat`）的結束碼說明；一頁顯示好幾種類型時，每種只印一次。`topictree help options` 說明通用選項、結束碼和環境變數。`topictree help add <kind>` 列出資料庫所宣告的某一個種類及其適用寫法。`topictree settings` 印出資料庫的種類、欄位和狀態。

| 類別 | 指令 |
|---|---|
| 讀取 | `now [<topic>] [--json]`（依狀態列出未完成的任務；指定主題時，列出它有效的決定、未完成的任務和頁面；`--json` 給程式用）、`topic list`（主題樹）、`log <topic>`、`find`（紀錄、頁面、條目和核取方塊，可篩選並附總計；`--json` 給程式用）、`settings`、`status` |
| 紀錄 | `add decision`、`add note`、`fix`、`refile`、`topic add`、`topic update`、`topic rename`、`topic merge` |
| 任務與頁面 | `add task`、`add <kind>`、`entry <page id>`（已關閉的任務用 `--after-close`）、`update <id>`（任務的狀態連同它的文字、核取方塊的狀態、頁面的欄位或條目的欄位）、`checkbox <page id>`、`anchor <entry or checkbox id>` |
| 清單 | `value add <field or list file> <value>`（某個欄位清單或主題樹的一個值） |
| 批次 | `batch [--dry-run]`：一次多筆紀錄、任務與頁面的寫入，從 stdin 每筆一行 JSON，全部一起落地或全都不寫（見下方「Job 與腳本」） |
| 自訂指令 | `commands [<word>]`（列出定義和問題，或顯示單一指令的詳細說明） |
| 規則 | `rules`：資料庫的 `about` 幾行，以及資料庫資料夾目前 commit 上給助手的規則；一定以 0 結束（見上方「一台機器上的多個資料庫」） |
| 手動修改 | `checkin <path>…` check in 在資料庫資料夾裡直接修改的內容：頁面、`topictree.yaml`、清單檔、指令檔、資料庫自己的檔案 |
| 確認 | `confirm <id> '<text>'`、`discard <id>`、`status <id>`：資料庫的提案，或整台機器的升級提案（`u…`，見下方「升級」），後者不需要資料庫 |
| 同步 | `sync`、`sync off`、`sync on`、`resolve`、`resolve --drop <n>` |
| 檢查 | `check [--full]`、`check -w <worktree>`、`check file`、`check --staged`、`check changes`、`scan`、`repair <id or path>` |
| 分支 | `worktree add\|list\|remove`、`git [-w <worktree>] <command>`、`pr create\|list\|view\|drop` |
| 設定 | `init [--dir <folder>] [--name <store name>]`（不加 `--dir` 且沒有選資料庫時，還沒存過的 `--remote` 放在 `~/topictree/<name>`）、`chat`（在指定的資料夾啟動助手程式，見上方「開啟對話」）、`backup [--dir <folder>]`（見下方「備份」）、`usage [--no-names]`、`usage --clear`（見下方「使用紀錄與除錯紀錄」）、`upgrade [--check] [--version <X.Y.Z>] [--force] [--backup]`（見下方「升級」）、`setup claude [--check \| --skills]`、`setup key`、`skill list\|copy\|diff\|rebase`、`identity`、`version` |
| 離開 | `deinit [--store <name>]`（把資料庫的設定從這台機器拿掉；資料庫資料夾裡有 remote 沒有的工作時會拒絕；見下方「讓機器離開資料庫」） |

- 文字透過加引號的 heredoc（`<<'EOF'`）從 stdin 傳入，指令只在 stdin 不是終端機時才讀取文字；`confirm` 的文字以參數傳入，`checkin` 的理由用 `--why` 傳入。文字可省略的指令（`add task`、`add <kind>`、`topic update`）會把 stdin 讀到結束：沒有文字時給 `</dev/null`。否則遇到一直開著的 pipe 會一直等待；stdin 是開著但沒有內容的 socket 時（例如某些助手的 shell），約一秒後會在沒有文字的情況下繼續，並說明這件事。
- `--set <key>=<value>` 設定資料庫宣告的欄位，`<key>=` 則清空它；狀態一律寫成 `--set state=<s>`，不論資料庫把它的狀態欄位叫什麼。
- 結束碼：0 完成並已 push（印出「Already: …」、沒有東西需要寫入時也是 0）；1 被拒絕，或保留為提案、或放在 pull request 分支上，設定的分支上什麼都沒寫入；3 已寫入這個資料庫資料夾、尚未 push（下一次寫入或 `topictree sync` 會 push；讀取不會），或 pull request 分支已 commit、尚未 push（由 `topictree sync` push）；對 `setup key` 而言，表示金鑰還在等著加到 GitHub 上。讀取指令（`now`、`find`、`status` 等）顯示完成時為 0，被拒絕時為 1；`check` 和 `scan` 找到東西時為 1；設定類指令為 0 或 1，`init` 在新資料庫資料夾還不能 push 時另有 3。2 表示內部錯誤（TopicTree 印出堆疊追蹤後停止）；128 加 n 表示訊號 n 結束了這次呼叫，與 shell 回報的方式相同（Ctrl-C 後為 130），被訊號中斷的寫入會先交還它的鎖。
- 拒絕時會指出哪裡有問題，以及正確的寫法。寫入的指令拒絕的是它自己的變更會帶進來的東西，而不是資料庫原本就有的內容。寫入、`now`、`log`、`find --topic`、`topic` 指令或 `value add --under` 指名的主題或值在樹裡找不到時，拒絕訊息會說明樹裡有哪個節點的名稱幾乎相同（複數結尾、大小寫，或空格、連字號、底線的差異；舊名稱也算），或哪個主題的其他名稱就是它，前提是同一個指令以那個節點取代這個名稱時會被接受：`The tree has <topic>, nearly the same name: use it if it is the same thing.` 或 `It is another name of <topic>: use that.`。它看的是這次變更完成後的樹，不會把指令所處理的主題指給它自己；變更沒有寫到的檔案，或沒有相近的名稱時，就不多說。
- **提示印在哪裡。** 提示是以 `note:` 開頭的一行，例如 `note: nothing is pushed from this store folder since …`，或是 `Pages edited but not checked in: …` 那一行。文字輸出且指令成功時，`now`、`find`、`log` 和 `topic list` 把 `note:` 行印在標準輸出，`now`、`log`、`topic list`、`sync` 和 `status` 把已編輯頁面的那一行印在標準輸出。加上 `--json` 時，標準輸出只有那份文件，指令印出的提示改印在標準錯誤。資料庫問題的數量（`1 format problem in 1 file; topictree check lists them.`）在 `now`、`find`、`log`、`topic list` 和 `settings` 印在標準錯誤，在 `sync` 和 `status` 則是報告裡的一行。
- 決定、筆記、修正或重新歸檔，如果與過去 24 小時內（依資料庫的當地時間）在同一個主題上寫入的同種類、同文字的紀錄重複（修正或重新歸檔：針對同一筆紀錄），會以 `already recorded as <id>` 拒絕（exit 1），這樣重複的呼叫不會寫入兩次。用同樣的字描述的新事件，要在文字裡寫出區別它的地方，例如時間或不同之處。
- `topic list` 會列出每個節點的名稱、說明和方括號標記。同一上層的節點會將名稱對齊。封閉樹的值會標出層級，例如 `[area]`，舊名稱放在 `[was: …]` 裡。主題的其他頂層值、其他名稱和相關主題，分別放在 `[also: …]`、`[names: …]` 和 `[related: …]` 裡；`now <topic>` 的標頭也顯示同樣的標記。在終端機上，列可能會依視窗寬度截短。當兩個主題，或一個主題和封閉樹的一個值，名稱幾乎相同，而且兩者的 `related:` 都沒有指名對方時，指令最後會印出一行 `note:`：最多十組，以及處理一組的兩個指令。操作範例的[整理主題](how-to.zh-TW.md#整理主題)會一步步說明。
- `topic update` 用 `--also`、`--names` 和 `--related` 取代這些清單（給空值就清空），只有後兩個清單能用 `--add-names` 和 `--add-related` 加入值；這兩個選項在寫入時才讀主題原有的清單，所以連續呼叫兩次，兩個值都會留下；`topic add` 不接受這兩個加入用的選項。兩台機器在彼此同步前各自寫入這些清單之一時（合併也算），以較晚的那筆紀錄的清單為準。
- `topic merge <from> <to>` 會保留兩個主題的其他名稱（`names`）和相關主題，所以用其中任何一個其他名稱搜尋，仍然找得到這個主題；被合併主題自己的名稱和它的舊名稱，則用 `now`、`log` 和 `find --topic` 找到它。新紀錄放不進去的，例如 ASCII 以外的名稱，或帶有資料庫拒絕的個資的名稱，會被略過，並用一則提示說明；留下來的主題已有的內容不會為此被改動，所以它自己有這類值時，被合併主題這一類的值不會加進去。`topic rename` 和 `topic merge` 會把主題頁一起移動；那一頁有尚未簽入的變更，或從未簽入（包括被 git 隱藏的）時，指令會停下來，並說明要先簽入。
- 主題的名稱和另一個主題、或封閉樹的某個值幾乎相同時，在給出名稱的地方就會告知：`topic add`、`topic rename`，以及給主題一個它原本沒有的名稱的 `topic update`，在 `batch` 和提案裡也一樣。幾乎相同是指只差大小寫、空格、連字號和底線（兩個數字之間的除外：`x-1-2` 和 `x-12` 不同），或只差複數字尾；比對的是主題的名稱、其他名稱和舊名稱，以及值的名稱和舊名稱。帶 `--test` 的寫入不會告知，以 `--test` 寫成的主題也不會被告知。`note:` 會點出另一個節點，並給兩種做法：
  - 兩者是不同的東西：`topic update <新名稱> --add-related <另一個>`。這會讓提示結束，兩個主題任一方的 `related:` 列出對方也會。
  - 兩者是同一個：若是主題，用 `topic merge <新名稱> <另一個>`，要先問使用者，因為合併之後，只有使用者能決定復原。若是封閉樹的值，用 `topic update <新名稱> --under <值> --add-related <值>` 把主題歸在它之下。細項層的值不接受主題掛在它底下，而掛在細項層上一層的值之下的主題會落在細項層，沒有任何紀錄能以它作為主要主題；這兩種情況，提示會要你用 `--topic <值>` 歸檔（細項層的值則用 `--topic <上層> --detail <值>`），用 `refile` 移動已歸的紀錄，再執行 `topic update <新名稱> --add-related <值>`。`topic merge <主題> <值>` 會被拒絕，不會寫入任何東西，拒絕訊息會說明上面哪一種做法適用。
- `log <topic>` 會將日期和種類對齊。任務條目顯示任務標題，有編號時放在標題前。頁面簽入顯示路徑，移除頁面時加上 `[removed]`。結束任務的條目標為 `[its closing entry]`。這個主題不是它們的主要主題時，紀錄和任務條目會標示經由哪裡相符：下層主題是 `[<topic>]`，其他是 `[also: <topic>]` 或 `[detail: <topic>]`，寫的是它們歸在的主題。紀錄另外會顯示適用的測試、session 和 job 標記。純文字輸出的主行以完整的項目 id 或路徑結尾。內文和相關 id 列在主行下方，縮排四格。在終端機上，列太寬時會截短標題，以騰出空間給標記和 id。如果標題只剩不到 12 格，標記和 id 會移到該列正下方、內文之上，縮排四格（見下方關於終端機的段落）。預設按日期列出最新的 30 筆。省略較舊的項目時，會印出加上 `--all` 的指令。在有多個資料庫的機器上，該指令會指定資料庫。
- 如果只給 `topictree find` 完整的項目 id 或任務編號，指令會列出指定的項目，每個只列一次。仍指向現行主題的舊 id 會找到該主題。找不到的 id 或編號，以及多個頁面共用的編號，都會寫到 stderr。找到的項目在文字和 `--json` 輸出中都照常篩選及總計。
- 查詢含其他搜尋詞，或使用 `--all-words` 時，每個字都必須符合同一個項目。這時任務編號也會找到用 id 指向該任務的項目，例如欄位裡寫著該 id 的筆記。用 `topictree find --all-words T12 T15` 找出同時提到兩個任務的項目。
- `find` 會將日期、種類和主題對齊，接著顯示標題和適用的標記。純文字輸出的每列都以完整的 id 或路徑結尾。在終端機上，列太寬時會截短標題，以騰出空間給標記和 id。如果標題只剩不到 12 格，標記和 id 會移到該列正下方，縮排四格（見下方關於終端機的段落）。使用 `--text` 時，它們在內文之前，內文也縮排同樣四格。有編號的任務會把編號放在標題前。使用 `--kind task` 時，任務的條目會以 `entry` 列顯示。摘要會省略日期欄已顯示的條目日期，文字超過 200 個字元時會截斷並加上 `...`。用 `--text` 查看全文。找不到符合的項目時，`find` 會印出 `No items.`，結束碼為 0。指令稿應執行 `find --json` 並檢查 `items` 陣列是否為空。
- `find --by page` 依頁面分組頁面、條目和核取方塊，紀錄則歸在 `(none)` 那一列。每個頁面列會顯示頁面的 ID（若有），並以第一個一級標題作為標題。頁面沒有一級標題時會顯示路徑。若層級或欄位也叫 `page`，請用 `level:page` 或 `field:page`。每個 `--by` 各產生一張表。每個 `--sum <field>` 除了提供整體總和，也為各列加總並計算略過的待填和無效值。涉及多個值的表格會把同一項目算入它的每個值。
- `Totals` 會在項目列表之前顯示，只列出非零的計數，包括納入統計的項目、沒有主題的項目、主題不在主題樹中的項目，以及排除的測試紀錄。在終端機上，表格的列太寬時，名稱會截短並以 `...` 結尾，數字則完整保留；如果有名稱放不下，且只剩不到 12 格，該表每一列的數字會移到名稱下方自成一行，縮排四格。不在終端機上時不截短。
- `--test` 把一筆紀錄標記為只為測試而寫；`topictree find --test` 列出這類紀錄。
- `now` 依狀態列出未完成的任務。每個任務的主行以完整 id 結尾，未完成的核取方塊縮排列在該行下方。在終端機上，列太寬時會截短標題，以騰出空間給標記和 id。如果標題只剩不到 12 格，它們會移到該列下方，縮排在任務之下（見下方關於終端機的段落）。含有未完成核取方塊而沒有任務列的頁面，也會列在第一個狀態群組。在主題小標下，每列省略主題，有負責人時會加上負責人標記。等待中的任務有多位負責人時，會在這些負責人的共同小標下列出一次。標題計算任務數。尚未到複查日期的延後任務會合計，並附上列出它們的指令。
- `now <topic>` 顯示有效的決定、未完成的任務、到期要複查的頁面，以及主題頁。各節標題顯示數量或 `: none`。決定的陳述與標題不同，或標題在終端機上被截短時，完整的陳述會列在主行下方。修訂連結也列在主行下方。適用時，主行會標示任務狀態、複查日期及經由其他主題相符的原因。頁面那一行說明頁面何時簽入，以及之後記錄了多少決定和筆記；上層主題的決定也算在內。整頁會讓輸出太長時，內容上方會有一行說明，並指出接下來顯示什麼：頁面的各個標題，以及頁面有的 Rules and limits 和 Pitfalls 兩節。還沒有主題頁時，會顯示頁面路徑及簽入指令。
- `now <topic>` 會標出主題頁裡最舊的 `as of <yyyy>-<mm>-<dd>` 日期超過 90 天的每一行，標記為 `[old: as of <date>, <n> days]`，並在上方加一行說明有幾行；只有輸出帶這些標記，不會因為日期而拒絕或詢問。
- **頁面的複查日期。** 資料庫為頁面宣告 `next_review` 日期欄位後，`now <topic>` 會在「Pages to review」下列出該主題中已到期的頁面，最早到期的排在前面，並標出各自已到期多久。已列在「Open tasks」下的到期頁面只在該處出現一次，並加上 `[review <date>, due]` 標記。`topictree find --where 'next_review<=today'` 會列出整個資料庫裡已到期的頁面。複查完後，用 `topictree update <page id> --set next_review=<yyyy>-<mm>-<dd>` 設定下次複查日期，用 `--set next_review=` 清除。

在終端機上，讀取指令（`now`、`topic list`、`log`、`find` 等）的標題用粗體，主行最多占用比終端機寬度少一格的空間。`now`、`log` 和 `find` 會截短標題，保留標記和 id。如果標題只剩不到 12 格，標記和 id 會另成一行，標題改用整個視窗寬度（仍太長才截短）。如果標記和 id 排不進同一行，id 會單獨一行；標記在標題旁排得下（兩者都完整）時留在標題旁，否則另成一行或幾行，排在 id 上方。只有獨占一行仍排不下的標記會被截短；id 一律不截短。`topic list` 和其他表格則直接截短該行。無法讀取寬度時使用 80 格。非空的 `NO_COLOR` 或 `TERM=dumb` 會停用粗體，仍保留寬度限制。Git Bash 的 mintty、管線與檔案使用純文字版面。名稱或路徑中的終端機控制字元和雙向文字控制字元會以 `\u202e` 等跳脫形式顯示，因此含有跳脫路徑的指令無法照原樣複製使用。

### 自訂指令

資料庫的指令檔預設為根目錄的 `commands.yaml`。可用 `topictree.yaml` 的 `commands:` 指定另一個相對於資料庫根目錄的可見路徑，位置須在排除的路徑和紀錄資料夾之外。TopicTree 個人設定檔 `config` 旁的本機 `commands.yaml` 適用於這台機器上的所有資料庫。兩份檔案都可省略，如有提供，須為不超過 256 KiB 的一般 YAML 檔案。

每份檔案將指令名稱對應到各自的定義。名稱以小寫英文字母開頭，最多 20 個字元，可用小寫英文字母、數字和連字號。內建名稱一律執行內建指令。兩份檔案若定義同一個名稱，TopicTree 會拒絕該自訂指令並指出兩份檔案。未知或重複的鍵、型別錯誤及其他無效欄位會使該項目停用。無法讀取或格式錯誤的檔案會整份停用。若無法讀取此次呼叫所用的資料庫指令檔或其設定，TopicTree 無法排除名稱衝突，因此也會擋下本機指令。內建指令仍可使用。

#### 定義欄位

每個項目都必須有 `about`，並在 `run` 和 `sh` 中擇一。其他欄位皆可省略。

| 欄位 | 用途 |
| --- | --- |
| `about` | 一行非空白文字，顯示在清單與說明中。 |
| `run` | YAML 字串清單，第一項為程式，後面可接固定引數。TopicTree 直接執行程式，並將呼叫時的引數接在後面。 |
| `sh` | 傳給 `sh -c` 的 POSIX shell 文字。Shell 透過 `$0` 取得指令名稱，透過 `"$@"` 取得引數。 |
| `usage` | 以指令名稱開頭的一行文字。預設為 `<word> [args…]`。 |
| `help` | 詳細說明，可寫成多行。 |
| `args` | 引數清單，每項含 `name`、`about` 及選填的布林值 `required`（預設 `false`）。這些欄位用於說明，收到的引數由子行程自行驗證。 |
| `examples` | 呼叫範例清單，每項有一行以指令名稱開頭的 `run` 和選填的 `about`。說明會自動補上 `topictree`。 |
| `ask` | 設為 `true` 時，助手及 job 的呼叫會先提出這次呼叫供使用者確認。預設為 `false`。 |
| `env` | 加到子行程環境的字串值對應表，可以覆寫 `PATH`。名稱須符合 `[A-Za-z_][A-Za-z0-9_]*`，且忽略大小寫後不得重複。`TOPICTREE_` 和 `TT_` 開頭的名稱，以及 `CLAUDECODE`、`CLAUDE_CODE_ENTRYPOINT`、`CLAUDE_CODE_SESSION_ID` 和 `AI_AGENT` 皆為保留名稱，也不分大小寫。 |
| `cwd` | 相對於資料庫根目錄且已存在的一般資料夾，本機定義同樣以資料庫根目錄為基準。預設為資料庫根目錄。 |
| `os` | 由 `darwin`、`linux`、`windows` 中擇一或多個，不可重複。省略時適用於所有平台。 |

`run` 的相對程式路徑以資料庫根目錄為基準，本機定義則以本機設定資料夾為基準。`cwd` 只改變子行程啟動的目錄。相對程式路徑和 `cwd` 都須留在各自的基準目錄內，且路徑不可經過符號連結或目錄接合點。只有程式名稱時，TopicTree 以資料庫根目錄為基準在 `PATH` 尋找，提出及確認指令提案時亦同。

在 Windows 上，`sh` 項目需要 `PATH` 上有 POSIX `sh`，例如 Git for Windows 的 shell。若要執行 shell 或批次腳本，需在 `run` 中指定直譯器。Windows 執行檔以交叉編譯建置，啟動行為已在 Unix 上驗證。

```yaml
build-pages:
  about: 用 just 建置指定的頁面。
  run: [just, build-pages]
check-js:
  about: 把選項傳給 npm 的測試腳本。
  run: [npm, run, test, --]
publish:
  about: 發布指定的 make 目標，預設為 publish-site。
  sh: 'if [ "$#" -eq 0 ]; then set -- publish-site; fi; exec make "$@"'
```

以上例子中，`build-pages` 會把引數交給 `just build-pages` 的 recipe。以 `--watch` 呼叫 `check-js` 會執行 `npm run test -- --watch`，將 `--watch` 交給測試腳本。不帶引數呼叫 `publish` 會執行 `make publish-site`，帶 `preview` 則會執行 `make preview`。

#### 執行指令

用 `topictree <word> [args…]` 執行，或在資料庫的短指令後加上指令名稱。TopicTree 只會在第一個子行程引數之前解讀 `--store <name>` 或 `--store=<name>`。也可在那裡用 `--` 結束 TopicTree 的選項，這個 `--` 會被移除。以 `--store home -- --store assets` 呼叫 `check-js` 時，會選取 `home` 資料庫，並把 `--store assets` 交給測試腳本。若要沿用預設資料庫並把開頭的 `--store` 交給子行程，就在指令名稱後立刻加上 `--`。`--store all` 或與短指令衝突的資料庫會被拒絕。`--help` 會交給子行程。要查看 TopicTree 對該定義的說明，請用 `topictree help <word>`。

立即執行時，子行程沿用 stdin、stdout 和 stderr。結束碼直接傳回，含義依子行程的慣例。找不到或無法啟動程式時傳回 127，包括相對路徑指向的程式不存在時。相對路徑無效或含有符號連結時會拒絕執行，並傳回 1。在 Unix 上因訊號終止時傳回 128 加上訊號編號。TopicTree 自己的診斷會寫到 stderr，並以 `topictree:` 開頭。立即執行時會使用資料庫目前的 checkout，無須鎖定資料庫，也不會 fetch 或執行整體資料庫檢查。建立和取用提案時會執行一般的資料庫設定檢查並取得鎖，啟動子行程前會釋放鎖。

TopicTree 將 `TOPICTREE_STORE` 設為所選資料庫的名稱（store main 為 `main`；只有 `TT_STORE_DIR` 指定、而設定檔沒有存下的資料夾才為空）、`TOPICTREE_STORE_DIR` 設為它的絕對路徑、`TOPICTREE_COMMAND` 設為指令名稱，並將 `TOPICTREE_COMMAND_FILE` 設為來源檔案的路徑。`TOPICTREE_DEPTH` 從 1 開始，深度 5 的子行程不能再啟動另一個自訂指令。`TOPICTREE_BY` 的值為 `agent` 或 `job:<name>`，使用者直接呼叫時為空。巢狀呼叫 TopicTree 預設沿用繼承的資料庫絕對路徑，即使指令變更設定檔的位置也是如此。明確指定 `--store` 時，則會從巢狀呼叫的設定檔選取資料庫。巢狀呼叫會保留原本的助手或 job 身分，即使由使用者確認後才執行也一樣。巢狀寫入依各自的路由與檢查執行。`confirm` 和 `discard` 必須在自訂指令之外執行，`batch` 只接受它支援的內建寫入指令。

#### 誰會被詢問，以及使用哪份檔案

TopicTree 透過非空值的 `CLAUDECODE`、`CLAUDE_CODE_ENTRYPOINT` 或 `AI_AGENT` 辨識助手，透過 `TOPICTREE_JOB` 辨識 job，並從巢狀呼叫繼承的資訊辨識呼叫者。使用者直接呼叫時，即使設了 `ask: true` 也會立即執行，並讀取磁碟上的資料庫指令檔與 `commands:` 設定。巢狀呼叫依最初呼叫者的身分處理，確認後才執行的指令也是如此。

助手和 job 從同一個 HEAD 快照讀取資料庫指令定義與 `commands:` 設定。若這個資料庫資料夾還沒有該版本的確認紀錄，TopicTree 會先提出確認。版本包含完整定義（包括說明和範例），以及納入版本的資料庫檔案在 HEAD 的 blob ID。還原到確認過的版本時，原有確認仍有效。確認紀錄保存在這個資料庫資料夾的 Git 目錄裡，新 clone 或升級後都從空白開始。排程 job 執行版本尚未確認的資料庫指令時，會留下提案並以結束碼 1 結束。已確認的版本和本機指令仍依 `ask: true` 的設定逐次詢問。TopicTree 從磁碟讀取本機檔案，且要求檔案位於所有 TopicTree 資料庫資料夾之外。

**對一個資料庫關閉確認。** 資料庫指令的確認預設開啟。要在這台機器上對某個資料庫關閉它，請手動把設定檔裡該資料庫區段的那一行改成 `confirm_commands = off`；沒有任何指令會設定它，而執行過 `topictree setup claude` 之後，Claude Code 的編輯工具要修改設定檔前會先詢問。之後助手和 job 呼叫這個資料庫的資料庫指令時會直接執行，不提出確認，也不記錄任何確認。不變的部分：`ask: true` 仍逐次詢問；納入版本的檔案仍必須與提交內容相同；本機指令不受影響；已在等待的提案仍可確認；以 `checkin` 簽入指令檔的修改仍需確認。沒有這一行、`on`，以及其他任何值都維持開啟確認；值為小寫，所以 `OFF` 視為開啟。空值（`confirm_commands =`）會被忽略，視同沒有這一行；要重新開啟確認，請寫上 `on`。確認關閉時，`topictree status` 會印出 `repository commands: confirmation off (confirm_commands = off in [store "work"] of <config path>)`。值無效時，確認狀態的那一行會說明問題。`topictree status --json` 的 `confirm_commands` 欄位提供實際生效的設定。`TT_STORE_DIR` 指定的資料夾若不是已存資料庫的資料夾，則維持開啟確認。`confirm_commands = off` 只對 `topictree init` 設定的資料庫資料夾有效。在 `init` 沒有設定過的資料夾（例如手動複製到已存路徑的儲存庫，其 git 設定裡沒有 `topictree.host`），助手或 job 執行資料庫指令時會被拒絕並指出該資料夾，`topictree status` 也同樣拒絕，直到 `topictree init` 設定好該資料夾為止。

助手或 job 呼叫資料庫指令時，TopicTree 會將 `run` 項目或 `sh` 常值字詞所指定、由 Git 追蹤的一般檔案納入版本。`run` 引數以工作目錄和資料庫根目錄為基準檢查，`sh` 字詞則在移除 shell 引號後，以工作目錄為基準檢查。透過 `PATH` 或項目的 `env: PATH` 覆寫值等方式解析到資料庫內的執行檔，必須是由 Git 追蹤的一般檔案，也會納入版本。這些檔案的位元組必須與提交中的 blob 完全相同，且不能有已暫存或未暫存的變更。Shell 展開、`sh` 文字自己改變的工作目錄或 PATH（`cd`、`PATH=… tool`），以及僅由子行程使用的檔案（例如由腳本載入的程式庫，或定義中未指名的配方檔），都不在版本範圍內。在 PATH 上找得到的 `run` 引數視為程式，因為 `env` 之類的包裝程式會執行它的引數。

提出確認時，TopicTree 會把 `topictree: proposed <id>`、原因、實際要執行的呼叫及確認指令寫到 stderr，並以結束碼 1 結束。此時子行程尚未執行，stdin 也保持未讀取。重複相同的待確認呼叫會沿用原提案。用 `topictree status` 列出提案，再用 `topictree status <id>` 查看完整的呼叫內容與 blob ID，然後交給使用者核對。確認文字顯示這次呼叫的來源、解析後的程式、引數、工作目錄、PATH、`env` 覆寫值，以及列出計入檔案與短 blob ID 的一行。空間不足時，TopicTree 先用摘要和項目數顯示 PATH，還不夠時再將檔案清單縮為檔案數與版本摘要。縮短後的 PATH 那一行會指向詳細狀態。確認時，TopicTree 以提案記下的 PATH 重建呼叫，而不是確認時所在 shell 的 PATH，子行程也以那個 PATH 執行，所以 job 或助手的提案可以在 PATH 不同的終端機確認。提案記下的 PATH 裡的每個資料夾，都必須也在確認時所在 shell 的 PATH 上，順序不拘（指令定義在 `env` 設了 `PATH` 時除外）。經由符號連結到達的資料夾，只有在沿途的連結和資料夾都屬於 root 時，才算是連結目標，例如 `/bin` 連到 `/usr/bin`。否則 `confirm` 會拒絕，列出多出來的資料夾，並印出加上它們的確認指令，檢查過後再執行。這條規則只看擁有者和權限模式，不讀存取控制清單（ACL）。確認文字經 shell 跳脫處理後若仍超過七行或 500 位元組，就會拒絕提案。請勿將機密放在 `env` 或引數裡，因為這些值會顯示並儲存。

確認沒有 `ask: true` 的資料庫指令，核准的是它的版本，而不是畫面上那一次呼叫：同一個版本之後可用任何引數執行，它的提案會在確認指令之前印出一行這樣說明，`topictree status <id>` 也會印出。確認有 `ask: true` 的指令（資料庫或本機）所提出的提案，只核准那一次呼叫，之後每一次助手或 job 的呼叫都會再提出；資料庫指令的提案會另外印出一行說明這一點，本機指令的確認不記錄任何東西。要讓指令執行的檔案算在版本裡，就把檔名寫成它的引數（`make -f Makefile`、`sh scripts/x.sh`），這些檔案的內容才會計入。引數有影響的指令請加上 `ask: true`，讓每一次助手或 job 的呼叫都詢問。腳本資料夾請在 `paths` 之下設為 `route: ask`，這樣腳本的變更在寫入前會先被詢問。

使用者同意後，照印出的樣子執行 `topictree confirm <id> '<text>'`。TopicTree 會重新比對指令定義、完整呼叫，以及計入的檔案在 HEAD 和磁碟上的內容。若內容已變更，或提案由較舊版本產生，請重新執行原指令以提出確認。確認資料庫指令時，TopicTree 會先記下核准的版本並取用提案，再將 stdin 接到空裝置後啟動子行程。若確認紀錄寫入失敗，提案仍會保留，子行程也不會啟動。若啟動失敗，則回傳 127，版本仍維持已確認。子行程沿用提出提案時的 Claude Code 工作階段，供巢狀寫入使用。用 `topictree discard <id>` 可丟棄提案而不留下確認紀錄。

版本確認用來防止未察覺的變更。助手偵測依賴環境變數，Claude Code 則在權限規則比對到直接執行的確認指令時詢問使用者。這些檢查是防誤操作的措施，無法作為防範惡意助手的安全邊界。腳本以呼叫者的權限執行，仍可讀取磁碟上的現有檔案。腳本直接進行的檔案或 Git 操作，沿用呼叫者的權限與適用的 Git hook。

#### 編輯指令檔

用 `topictree check file <repository path> <file on disk>` 檢查資料庫指令檔的草稿。第一個路徑是 `topictree.yaml` 中 `commands:` 設定的路徑，預設為 `commands.yaml`。TopicTree 會檢查草稿中的指令定義，以及它們在資料庫中的 `cwd` 資料夾，有問題時結束碼為 1。

編輯資料庫指令檔後，用 `topictree checkin <path>` 檢入。變更需要確認，若有更嚴格的路由，會送到 pull request 分支或被拒絕。若變更了 `commands:` 的設定，新舊兩個檔案路徑都適用同一個規則。手動 commit 適用與設定檔編輯相同的路由規則。

使用者可以直接編輯本機檔案。`topictree setup claude` 會為該檔案的絕對路徑加入 `Edit` 的 ask 規則，讓 Claude Code 的檔案編輯工具修改它之前先詢問。已完成設定的機器可再執行一次 setup 加入此規則。子行程的寫入及其他助手的編輯工具不在此規則的範圍內。

#### 查看可用指令

執行 `topictree commands` 可查看各指令的名稱、簡介、適用的標記及來源檔案。資料庫指令的路徑相對於資料庫根目錄，本機指令使用絕對路徑。清單省略預設值 `ask: false` 和 `os: all`。`[ask]` 表示 `ask: true`，`[os: …]` 列出受限時支援的作業系統，`[disk: …]` 標示磁碟上相對於 HEAD 新增、變更或移除的定義。清單也列出拒絕原因和檔案問題，結束碼為 0。加上 `--store <name>` 可查看其他資料庫。清單與詳細說明採用和執行時相同的解析方式，會指出正在使用哪個版本的資料庫定義。任一版本無法讀取時，會回報問題，且不據此推斷差異。顯示定義時，終端機控制字元和雙向文字控制字元會以跳脫形式呈現。

`topictree check` 也會回報指令檔問題。它檢查的現行定義與 `topictree commands` 相同，遇到名稱衝突時會指出兩個檔案。由助手或 job 執行時，也會回報工作副本中 HEAD 沒有的定義問題，並標上 `[working copy]`。這些問題會計入 `check` 的結果，使結束碼為 1，內建寫入指令仍可使用。使用 `--store all` 時，會將每個資料庫的指令檔與共用的本機指令檔比對。本機指令的定義錯誤只會列出一次，本機指令的 `cwd` 資料夾問題會列在受影響的資料庫下。

用 `topictree help <word>` 或 `topictree commands <word>` 查看詳細說明。`options` 是通用說明的保留字。`topictree commands` 會回報同名的自訂指令與保留字衝突。明確指定資料庫或已登錄多個資料庫時，具名資料庫的指令用法和範例會在指令名稱後立刻加上 `--store <name>`。`topictree help` 的末尾附上所選資料庫的指令摘要，並指出無法讀取的指令檔。沒有資料庫時也能查看內建說明。

### 依欄位篩選

可重複指定 `--where`，項目必須符合每個條件。宣告的欄位和任務的 `owner`、`recheck`、`blocked_by` 都可使用 `key=value` 或 `key!=value`。欄位有多個值時，只要其中一個值相等就符合等於條件，所有值都不同才符合不等於條件。日期和數字也可用 `<`、`<=`、`>`、`>=` 比較。在 shell 裡請用引號包住篩選條件。`today` 是資料庫時區的當天。

用 `key:none` 找出未填值的項目，用 `key:pending` 找出填了欄位待定文字的項目。比較時會回報略過的待定值和無效值數量。要依頁面的欄位值篩選其條目或核取方塊，請指定 `--part entry` 或 `--part checkbox`。

請把筆記的原始日期存入宣告的日期欄位，例如將 `original_date` 宣告為 `type: date`，再用 `--where 'original_date=2026-11-15'` 查詢。`--date` 讀取的是紀錄本身的時間。

## 任務

- `topictree add task --title '<text>'` 在任務資料夾建立一個任務頁，除非該種類的 `path` 另有指定，否則命名為 `<date> <title>`；`--set state=<s>` 指定它的起始狀態（否則是第一個未完成狀態），`--parent <task>` 指定它的上層任務，stdin 傳入的文字（如果有）是它的內文。
- 用 `topictree update <task> --set state=<s>` 變更狀態，並從 stdin 傳入必填的文字。TopicTree 會在同一個 commit 寫入條目和狀態。`--set owner=`、`recheck=` 和 `blocked_by=` 可在同一個指令更新頁面。關閉任務時會清除 `recheck` 和 `owner`，除非指令提供該欄位，或關閉狀態的 `needs` 包含該欄位。
- `topictree settings` 會列出每個狀態需要的欄位。在 `topictree.yaml` 的 `states` 下宣告這些要求。`needs` 裡逐一列出的欄位都須填寫，內層清單則至少須填其中一個。可指定 `owner`、`recheck`、填有項目 ID 的 `blocked_by`，或已宣告且可用於任務頁面的欄位。

  ```yaml
  states:
    - todo: open
    - deferred: {category: open, needs: [recheck]}
    - waiting: {category: open, needs: [[owner, blocked_by]]}
    - done: closed-done
  ```

  省略 `needs` 會保留預設要求。`waiting` 需要 `owner` 或 `blocked_by`，`monitoring` 需要 `recheck`。`needs: []` 會移除該狀態的預設要求。若設定新增的要求有既有任務尚未符合，請先在這些頁面補上欄位，再連同 `topictree.yaml` 一起 check in。
- 條目範本含有 `{title}` 時，`topictree entry <page id>` 會把 stdin 的第一行當作標題。範本省略 `{title}` 時，指令選項會填好條目起始行，stdin 可傳入內文。沒有內文時請用 `</dev/null`。指令會依頁面格式檢查條目。只有任務條目會用 `Already` 檢查是否已有相同條目，而且任務條目範本必須保留 `{title}`。
- `topictree entry <task>` 加入一個不變更狀態的條目。
- **不會改變任何東西的寫入不會進行**，任何時候都一樣：一個條目的日期、文字（忽略空白，區分大小寫）和欄位都與任務已有的某個條目相同時，會印出 `Already: <task> holds this entry (…); nothing written.`；要求已關閉的任務改成它本來就是的關閉狀態時，會印出 `Already: <task> is <state> already, so the text was not added.`，並列出接下來的兩種做法（結案後補記一筆條目，或重新開啟任務）：兩者都以 exit 0 結束。只要腳本依來源為它的條目標日期（`--date`），而且任務的狀態自那之後沒有改變，對同一個來源再執行一次也不會重複寫入任何東西：任務重新開啟後再重複一次的關閉是新的變更，會再寫入一次它的條目。
- **關閉之後**，遲來的回覆或修補要透過 `topictree entry <task> --after-close`：條目的標題以標記 `(after close)` 開頭，狀態不變。對已關閉的任務，其他不變更狀態的條目都會被拒絕。在已關閉的任務上，最後一個沒有這個標記的條目就是關閉條目。
- 手動關閉、沒有關閉條目的任務，會在下一次帶文字執行 `update <task> --set state=<that closed state>` 時得到它。
- `topictree update <entry id> --set <field>=<value> --was <old value>` 變更條目起始行範本中由資料庫宣告的一個欄位，已關閉任務的條目也可以更新。指令會拒絕變更 `{date}`、`{time}`、`{title}` 及起始行範本以外的欄位。使用不穩定的 ID（例如 `<page id>/<date>/<n>`）時，必須加上 `--was` 或 `--was-pending`。若 ID 有錨點，這兩個選項可省略。用 `--was-pending` 比對欄位設定的待填文字，例如 `topictree update <entry id> --set hour=3 --was-pending`。shell 可能把未加引號的 `~` 展開成家目錄。
- 舊值會以此次寫入所依據的 commit 為準來比對。同一天的兩筆條目仍可能有相同的舊值，因此請核對指令輸出及 commit 訊息所列的修改前後兩行。要撤銷變更，請設回原值，並用 `--was` 指定剛寫入的值。`edit` 頁面依寫入路由處理，`append` 頁面就地修改時須經確認，`frozen` 頁面則拒絕這項變更。
- 更新最後一筆條目時，可能與另一台機器在它後面新增條目的變更發生衝突。同步停止且 `topictree resolve` 將更新擱置後，重新執行更新指令會在新的基準上再比對一次舊值。變更欄位也會改變任務條目用來判斷 `Already` 的比對值。再用原本的欄位值執行原先的 `entry` 指令，會新增第二筆條目。
- 核取方塊：`topictree checkbox <page id>` 加入一個未完成的核取方塊（它的那一行從 stdin 傳入）；`topictree update <checkbox id> --set state=<s>` 把它關閉、丟棄或重新打開，不需要文字；核取方塊只分未完成、完成、丟棄三種，所以它接受資料庫中各類的第一個狀態（預設為 `todo`、`done`、`dropped`）。

`topictree git` 在資料庫資料夾或 worktree 裡執行一小組 git 指令（`status`、`log`、`show`、`diff`、`branch`、`worktree list`、`fetch`、`commit`、`push`、`pull`、`merge`），參數依每個指令的清單重新組成；其他任何指令都會被拒絕。

`topictree worktree list` 顯示連結的 worktree 數量，每個 worktree 各佔一行，依序顯示名稱、方括號裡的狀態、分支和路徑。處於 detached HEAD 的 worktree 將分支欄留空。讀不到的 worktree 會顯示 `uncommitted changes: unknown`，並附上 git 的原因。如果資料列超過終端機寬度，將輸出重新導向檔案即可保留完整路徑。沒有連結的 worktree 時，指令只印一行，並附上新增 worktree 的指令。

## 路由、提案與確認

資料庫的設定為資料夾指定路由（`paths` 某一項裡的 `route`、`default_route`），也為刪除、改名和搬移指定路由（`operations`）：

- `main`：寫入直接進到設定的分支。
- `ask`：使用者先確認變更。這次寫入什麼都不寫：它印出 `proposed <id>` 和變更內容，把提案存在資料庫資料夾的 git 資料夾裡（絕不 push），以 exit 1 結束，並印出確認它的指令 `topictree confirm <id> '<text>'`，其中的文字就是變更本身。助手把變更給使用者看；使用者同意時，助手單獨、完全照印出的樣子執行那個指令。在 Claude Code 裡，`topictree setup claude` 加入的 ask 規則會把每一個這樣的呼叫交給使用者，詢問畫面顯示指令和它的變更；文字不是這個變更的 `confirm` 會被拒絕。`confirm` 會依資料庫當時的狀態重新產生變更，如果變更已經不同，會給出一個較新的指令。`topictree discard <id>` 丟棄一個提案；`topictree status` 列出等待中的提案。
- `pr`：變更放在它自己的分支上，開一個 pull request（在 GitLab 上是 merge request），由使用者合併。`checkin` 自己建立那個分支（`topictree/<id>`）、push 它、印出 `pr topictree/<id>`，並以 exit 1 結束（分支無法 push 時是 3：由 `topictree sync` push）；接著用 `topictree pr create topictree/<id>` 開出這個 pull request。對這類路徑的其他寫入都會被拒絕，並指出要用的 worktree。 pull request 結束後，下一次寫入或 `topictree sync` 會刪掉資料庫資料夾裡的這個分支；如果上面有 TopicTree 從沒在遠端看過的 commit，分支會留下，由 `topictree status` 顯示：`topictree pr create` 會 push 它並開新的 pull request，`topictree pr drop` 會刪除它。
- `refused`：只有使用者可以改這個路徑。

`topictree.yaml`、清單檔和[資料庫指令檔](#編輯指令檔)的變更，即使沒有為它們寫路由，也需要使用者確認。紀錄的修復也一樣。資料庫若設有更嚴格的路由，仍依該路由處理。使用者自己的 commit（作者 e-mail 列在 `owners` 底下，並在助手執行或 job 之外建立）可以通過每一種路由。TopicTree 從不合併 pull request。

資料夾的寫入模式會擋下它的路由放行的部分內容（見上面的「寫入模式」）。頁面種類可以保護某些段落（只有使用者可以修改）。

**減少確認。** 哪些變更需要使用者確認，由資料庫自己的設定決定；資料庫被問得太頻繁時，就改這些設定（這次 `topictree.yaml` 的變更同樣要確認）：

- 資料夾的路由是 `main`，或資料夾沒有路由而資料庫也沒設 `default_route` 時，寫入直接進去。排程工作寫入的資料夾可以設 `route: main`。
- `operations` 為刪除、改名和搬移指定路由，沒設的一律是 `ask`：`operations: {rename: main, move: main}` 讓改名和搬移直接進去。
- 寫入模式 `edit` 接受任何變更；`append` 和 `frozen` 會把其他變更變成提案。
- `topictree.yaml`、清單檔和資料庫指令檔的變更走確認路由，或更嚴格的路由。

幾個變更可以共用一次確認。加進同一個清單檔的幾個值，或幾個檔案的改名，在一次編輯裡做完，用一個 `topictree checkin <path>…` check in（改名要列出新舊兩個路徑）：一個提案，一次確認。同一個清單檔的幾個 `topictree value add` 提案，可以一個接一個確認。同一個檔案的兩次 check-in 則不行：其中一個確認之後，另一個因為檔案已經變了，就無法再做：請丟棄它（`topictree discard <id>`），還有變更沒 check in 的檔案，再 check in 一次。

**沒有人在場的排程工作。** 寫入時給某個欄位一個清單裡還沒有的值，會被拒絕，拒絕訊息會指出 `topictree value add`。排程工作先寫入這一項但不帶那個欄位，並提議這個新值。提案會等使用者處理（`topictree status` 列出它）；使用者確認後，用 `topictree update <id> --set <field>=<value>` 在頁面或任務上補上這個欄位。那個欄位是必填時，排程工作把這一項留給使用者，並回報它。

## 同步，以及兩台機器改了同一個檔案時

自動同步開啟時，寫入的指令會在寫入前 fetch 並整合遠端，寫入後 push；讀取的指令（`now`、`log`、`find`、`topic list`、`settings`、`check`）在上次 fetch 超過一分鐘時會 fetch，並納入可以快轉的部分；它們從不 commit、push 或刪除。`topictree sync off` 讓這個資料庫資料夾的寫入只留在本機、讀取不連網路，直到執行 `topictree sync`；`topictree sync on` 把自動同步開回來，下一次寫入或 `topictree sync` 會 push 在等待的 commit；這個開關只屬於這個資料庫資料夾。`topictree sync` 會在結果之後說明這次 sync 從遠端 fetch 了幾個 commit（`pushed 1; took in 2 commits`），只有在有 push、重新套用或沒有東西可 push 的 sync fetch 到新的 commit 時才會說明；停下或被拒絕的 sync 不會回報。`topictree status` 顯示在等待的東西。

**`topictree status`** 先顯示資料庫資料夾、路徑來源、主機與分支，有多個資料庫時接著列出其他資料庫。然後列出待處理的事項，沒有時印出 `Nothing waits:`。提案、pull request 分支與擱置的變更都會列出建立時間，採資料庫時區，顯示到分鐘。`files not checked in:` 列出可 check in 的路徑；等待中的 check in 提案所含的檔案不會列在這裡（也不列在 `Pages edited but not checked in:`），即使提案提出後該檔案又被修改也一樣，因為提案本身就是那份提示；但提案提出後，它所含的任何檔案只要在資料庫裡有變動，該提案就不能再確認，它的檔案會重新列出。遇到他人的修改或路由拒絕的檔案，請告知使用者。後面還可能有提示訊息。

以下各行只在狀態和平常不同時出現。

- `commits not pushed:` 顯示非零數量，有遠端但無法計算時顯示 `unknown`。沒有遠端的資料庫會印出 `remote: none`，省略尚未 push 的數量和上次 fetch 的時間。
- 確認關閉或設定有問題時，會顯示 `repository commands:`。使用紀錄開啟或設定有問題時，會顯示 `usage log:`。
- 寫入留在這個資料庫資料夾時，會顯示 `automatic sync: off`。有遠端時，上次成功的 fetch 超過 24 小時、從未記錄或無法讀取，才會顯示 `last fetch:`。
- `worktrees:` 顯示非零的連結 worktree 數量。資料夾自己的金鑰正在使用或需要設定時，會顯示 `credential:`。

文字版 status 無法讀取某個值時會顯示 `unknown`。若無法讀取判斷待處理事項所需的資料，就不會顯示 `Nothing waits`。無法讀取的技能範本會列出路徑並標為 `unknown`。若無法讀取洩漏警示所指的檔案，其路徑會標為 `unknown`，與已確認的洩漏項目一併列出。提案、分支或擱置檔案的紀錄時間缺漏或無效時，該列會顯示 `made unknown`。

**`topictree status --json`** 為一個資料庫印出一個 JSON 物件。`version` 是 JSON 格式版本（目前為 `1`），`branch` 是設定的 Git 分支，`automatic_sync` 是自動同步開關（`"on"` 或 `"off"`），`seconds_since_fetch` 是距上次有紀錄的成功 fetch 經過的秒數，紀錄的時間缺漏、無法讀取或格式不正確時為 `null`。`commits_not_pushed` 是本機超出遠端分支的 commit 數，無法計算時為 `0`。`not_taken_in` 是資料庫尚未納入的遠端 commit 數。沒有同步阻礙時，`sync_stop` 為 `null`，有阻礙時則是物件，含 `state`（狀態）、`reason`（原因）、`outcome`（說明）、`commit`（相關 commit ID 或 `null`）、`since`（首次看到阻礙時的本機日期與時間）、`not_taken_in`（尚未納入的遠端 commit 數）與 `newer_format`（字串形式的遠端格式版本或 `null`）。`store_unusable` 是資料庫無法使用的原因，或為 `null`；執行 `topictree check` 可查看修復清單。`skill_notices` 在有技能設定訊息時出現，列出這些訊息。`store_folder` 是選定資料夾的絕對路徑，`store_folder_from` 說明選用該資料夾的依據。`host` 是資料夾的主機名稱或 `null`，`store_name` 是儲存的資料庫名稱，未命名時為空字串，`other_stores` 列出這台機器上儲存的其他資料庫名稱。Git 能取得 `origin` 的 URL 時，`remote` 為 `true`。`confirm_commands` 與 `usage_log` 分別是 repo 指令確認與使用記錄的實際開關（`"on"` 或 `"off"`）。`files_not_checked_in` 列出可 check in 的工作目錄變更，路徑相對於資料庫資料夾，不論是否有等待中的提案含有其中的檔案，`proposals` 列出等待確認的提案 ID（等待中的升級提案不在其中，請見 `upgrade_proposal`），`pr_branches` 列出資料庫保留的 pull request 分支全名。`worktrees` 是 TopicTree 列出的連結 worktree 數量。資料夾沒有自己的金鑰時，`credential` 為 `null`，Git 已設定使用該金鑰時為 `"in_use"`，有金鑰但尚未這樣設定時為 `"not_in_use"`。`upgrade_proposal` 是這台機器上等待中的升級提案 ID（取可讀取的最新一個，過期的也算），沒有等待中的提案或都無法讀取時為 `null`；`topictree status <id>` 會告訴你指名的升級提案是否仍能確認。`claude_entries_missing` 是文字版 `status` 判定缺少的 Claude Code 權限項目數，只算 `deny` 與 `ask`，缺少的 `allow` 不算，沒有缺少時為 `0`。沒有判定任何東西時為 `null`：沒有 Claude Code 資料夾、其 `settings.json` 沒有任何 TopicTree 項目（空的 `{}` 也算）、沒有儲存的資料庫，或檔案無法讀取或判定。

資料庫的 `sync` 設定決定遠端移動後如何整合：`merge`（預設）或 `rebase`（把這個資料庫資料夾尚未 push 的 commit 重新套用到遠端的最新位置）。這些 commit 中若有手動做的合併，而略過它重新套用會得到不同的檔案（例如在合併時解決的衝突、加進去的文字），`rebase` 的資料庫也會改用合併，合併裡的內容就不會遺失。兩者都不改寫已 push 的 commit，也不強制任何操作。整合之後，push 之前會再檢查一次這個資料庫資料夾尚未 push 的 commit。

**編號衝突。** 在這個資料庫資料夾無法 push 時編號的任務（`serial` 欄位的編號），它的編號可能被另一台機器的任務用掉。這時 push 前的檢查會停下，指出兩個任務和 `topictree update <task> --renumber`；這個指令給這個資料庫資料夾尚未 push 的任務下一個空著的編號；在 `sync: rebase` 的資料庫裡，它會用新編號重新做出尚未 push 的 commit；這些 commit 中若有手動做的合併，則和 `merge` 的資料庫一樣，另外用一個 commit 改編號。已 push 的東西都不變。之後告訴看過舊編號的人。

**同步停下來時。** `topictree sync` 的第一行說出停止的原因，`topictree status` 會一直說到它結束為止。`sync: stopped, conflict in <path>` 和 `sync: stopped, uncommitted change in <path>` 讓這個資料庫資料夾落後遠端（`status` 顯示 `behind the remote since <time>`）：前者用 `topictree resolve` 處理（說明見下），後者把那個檔案的變更 check in，或留給改它的人。如果是手動暫存（staged）的檔案或連結，擋在遠端的變更要放資料夾或檔案的位置，則照那一行下面的訊息所說的步驟做。`sync: stopped by the check before the push: <problem>` 不一樣：遠端來的 commit 會照常納入，但這個資料庫資料夾尚未 push 的 commit 帶來了 push 前的檢查會拒絕的問題（例如某筆紀錄缺少遠端的設定現在要求的欄位）。結束碼是 3，之後的寫入照常進行並和其他 commit 一起等著，什麼都不會 push：`status` 顯示 `pushes held back since <time>`，每個讀取指令都會註明沒有東西被 push，`status --json` 的 `sync_stop` 狀態是 `held back`。TopicTree 不會為了通過檢查而改動任何 commit，也不會再加 commit 去掩蓋問題。後來的 push 前檢查通過時，這個擋住就結束：例如另一台機器的 commit 改了設定；或者問題出在某筆紀錄的內容時（例如缺少一個欄位），你確認了對那筆紀錄的 `topictree repair`。等待中的 commit 本身的變更帶來的問題（例如路由或受保護段落拒收的變更），repair 不會讓它結束。等待中的每個 commit 隨後會被 push 出去，最晚在下一次 `topictree sync`。

兩台機器改了同一個檔案的不同部分時，就像任何 repo 一樣由 git 整合。兩邊都改了同幾行時，TopicTree 不替你選：整合因這樣的衝突停下時，這次嘗試會完全復原，這次寫入保留在這個資料庫資料夾裡（exit 3），而且在解決之前每次呼叫都會提到它。接著 `topictree resolve` 會把這個資料庫資料夾中改到衝突檔案、尚未 push 的 commit 整個擱到一旁（連同它們在其他檔案裡的變更，以及建立在它們之上的 commit），把這個資料庫資料夾的各個版本保存在資料庫資料夾的 git 資料夾裡，納入遠端的 commit，push 其餘部分，並把這個資料庫資料夾的各個版本和現在的版本並列印出。助手在新版本上重做每一個擱在一旁的變更再 check in，或重新執行它產生的寫入；全部重做完之後，用 `topictree resolve --drop <n>` 丟棄擱在一旁的內容（它本身什麼都不檢查）。兩個版本對同一件事有不同的值時，由使用者選擇。

**清單檔。** 兩台機器各自在同一個清單檔加一個值時，通常加在同一個位置，也就是檔案的最後，所以整合會因衝突停下。資料庫可以改讓 git 合併這樣的新增：在資料庫自己的 `.gitattributes` 裡加一行像 `lists/*.md merge=union` 這樣的設定（換成它的清單資料夾路徑），git 就會保留兩邊的行。TopicTree 自己不寫這一行；`.gitattributes` 是隱藏檔，要在 worktree 裡或由使用者自己的 commit 修改。兩台機器改了同樣的幾行時，git 會保留兩個版本：push 前的檢查會因為某個值列了兩次而停下，直到拿掉其中一行，並再次 check in 這個清單檔。

## 手動修改

- **在資料庫資料夾裡**：頁面、任務頁、`topictree.yaml`、清單檔、指令檔或資料庫自己的檔案直接修改，再用 `topictree checkin <path>…` check in（主題頁要加 `--why '<one line>'`）。多個路徑合成一個 commit，依其中最嚴格的路由處理。`topictree.yaml`、清單檔和指令檔要等使用者確認，除非更嚴格的路由把它們送去 pull request 或拒絕它們。`checkin` 拒絕只能新增的紀錄資料夾裡的紀錄，那裡的紀錄只能透過各自的指令變更。
- 任務資料夾或自訂頁面種類的資料夾可以包含 `asset` 資料夾。每個資產資料夾都要用實際路徑各寫一個 `paths` 項目。未指定的 `write` 和 `route` 會沿用上層設定。用 `topictree checkin` 納入資產檔案。裡面的 Markdown 會當成資產，更深一層的種類只能指定為 `excluded`。
- **在 worktree 裡**，處理較大的修改，或資料庫資料夾的路由擋下的內容：`topictree worktree add <name>` 從遠端上設定的分支建立一個分支，放在 `<store folder>.worktrees/<name>`；`topictree git -w <name> commit` 和 `push` 用來 commit 和 push（整個訊息都放在 `-m` 裡：摘要、一個空行，然後是內文，trailer 放在最後，可用加引號的 heredoc 傳入：`-m "$(cat <<'EOF'`、訊息各行，然後 `EOF` 和 `)"` 各自獨立一行，也就是 commit 被拒絕時印出的寫法；多個 `-m` 會以段落相接；以 TopicTree 自己的鍵（例如 `Topic:` 或 `Session:`）開頭的行會被拒絕；不讀 stdin，放在 stdin 的文字會被拒絕）；`topictree check -w <name>` 檢查整個分支；`topictree pr create <name>` 開出 pull request，標題、一個空行和說明從 stdin 傳入；使用者合併後，`topictree worktree remove <name>` 移除 worktree 和已合併的分支，遠端上的也一起移除；那個 worktree 裡 git 忽略的檔案也會一併刪除，不需要 `--force`，所以要留的先複製出來。`topictree pr view <number>` 會附上 TopicTree 對該 pull request 各個 commit 的檢查結果，作為給使用者在合併前參考的建議判斷。

## 檢查、警示與修復

- 每次寫入 TopicTree 自己的路徑（紀錄、主題頁、任務頁、清單、設定、宣告種類的頁面），在 commit 之前都會檢查：格式；已知的主題和值；能夠解析的指向；重複；衝突標記；只能是一般檔案；以及拒收規則，範圍包括這些檔案和 commit 訊息：預設擋金鑰、token 和密碼；資料庫打開個資時，也擋 e-mail 地址、電話與身分證號碼、街道地址。資料庫的 `refuse` 設定可以開關這兩組（`secrets`、`personal_data`）、個別放行某幾種內建類型（`allow`），也可以多擋（`add`）：自己的規則（每條是一個名稱和一個正規表示式，擋下時說出它的名稱）；只寫內建類型的名稱，單獨打開那一種；或內建類型的名稱加上自己的正規表示式，取代它原本的規則。`topictree settings` 會在「Refusals」下列出資料庫的設定。`allow:`（`add decision` 的 `--allow`，以及決定紀錄的 `allow:`）要照拒收訊息所說的名稱寫出每個類型，不加冠詞（`e-mail address`，不是 `an e-mail address`）；`allow:` 寫了不是被拒收的類型時，`check` 會在該問題的修正中這樣說明。每次寫入，不論哪個路徑，都依該路徑的路由處理。
- 沒有任何 `paths` 項目涵蓋的資料庫自己的檔案只依路徑處理：裡面的內容不檢查，拒收規則也不套用，任何檔案的名稱都不檢查。`asset` 資料夾裡的檔案要符合只能是一般檔案的規則和拒收規則，但 TopicTree 視為非文字的檔案除外（不以 `.md` 結尾，而且不是有效的 UTF-8 或含有零位元組），任何拒收檢查都不讀它。不該放進去的東西，由寫入的人自己把關。
- 用 `git commit` 做 commit 時，資料庫資料夾的 git hook 也會執行同樣的檢查，所以助手在那裡用一般 git 做的 commit 也要通過。使用者自己的 commit，大多數問題只會警告，仍會通過。檔案裡有金鑰、密碼或個資時，如果沒有排在前面的其他問題（例如缺標題、改了既有紀錄、檔案可執行），commit 會被擋下；如果有，就另外印一則警告，指出那一行，以及遠端是否已經有它。下一次 push 會送出每一個含有那一行的 commit：要從那個 commit 本身移除（`git commit --amend`），因為只在後來的 commit 裡刪掉，歷史裡仍留著它。git 沒有執行 commit hook 的 commit，不會有這則警告。
- 每段文字只依拒收規則掃描一次：結果存在資料庫資料夾的 git 資料夾裡（`.git/topictree/scan-cache`，不會 push），依文字內容、放行的種類和程式的原始碼記錄，之後讀到同樣的文字就沿用；兩種方式得到的結果相同。TopicTree 自己的 push 只在 push 前檢查一次，pre-push hook 不會再檢查同一段範圍。手動的 push 照樣完整檢查。
- 從遠端來的 commit 不論內容都會納入。其中若有外洩內容，會發出 ALERT，指出檔案、行、commit，以及移除那一行的步驟；其他問題放進待修清單。
- `topictree check` 列出資料庫的問題，每項附上修正方式。`status` 和每次同步都會摘要資料庫的待修清單。設定或資料的問題可以靠修改設定或清單、靠一筆取代該值的新紀錄，或靠 `topictree repair <id or path>`（修正後的完整檔案從 stdin 傳入）修復，後者需要使用者確認。`check` 先印出各項問題，最後印一行含數量的結尾，例如 `2 problems in 1 file.`（沒有問題時是 `No problems.`；設定使寫入停止時，數量後接 `; writing commands stop until topictree.yaml is fixed.`）。`check --full` 在那一行之後印出只有它才找得到的項目：連結與引用（沒有發現時印一行說明沒有，有發現時列出並以自己的數量結尾，例如 `2 findings.`），以及索引與檔案不一致時的一行；只有這類項目、沒有一般問題的資料庫，不會印出問題那一行。宣告了但不存在的清單檔視為空清單，`check` 用 `note: missing list files, each read as an empty list: <paths>.` 說明：有問題時印在問題行之前，沒有問題時印在 `No problems.` 之後。
- 在頁面的 frontmatter 中，YAML 會在未加引號的值遇到 ` #`（空格或 tab 後接 `#`）時結束這個值，並把該行其餘部分當成註解，因此 `note: waiting on Issue #10 fix` 只會讀到 `waiting on Issue`。刻意寫在值後面的註解看起來完全一樣，也會被回報。寫成 `#…` 的值（`issue: #10`、`tags:` 下的 `- #home`、`due: # yyyy-mm-dd`）會被讀成空值，也以同樣方式回報。以 `#` 開頭的值請加上引號（`issue: "#10"`），格式提示請寫在自己的一行；問題的修正說明會給出照這樣改寫後的那一行。明確的 null（`~` 或 `null`）後面接註解時，會回報為截斷；修正方式只有把註解移到自己的一行，因為加上引號會把 null 變成文字。`check` 和 `check file` 會逐一回報這樣的值及其 key 和行號，包括頁面和頁面種類範本的 frontmatter。頁面或範本含有這樣的值時，`checkin` 會拒絕，即使這個值在修改前就已存在。其他寫入指令只拒絕自己的變更會帶進的這種值：在已含有這種值的頁面加上條目，仍會寫入。`update` 會拒絕變更值被截斷的 key，並指出是哪一個。新頁面的截斷值若來自範本的某一行，`add` 會拒絕，並指出範本的那一行。請為值加上引號（`note: "waiting on Issue #10 fix"`），或把註解移到自己的一行。加引號的值、區塊值（`|` 或 `>`），以及前面沒有空格的 `#`（例如網址中的）不會被截斷。TopicTree 自己寫入時會為這類值加上引號，填入範本預留位置的值也一樣；範本在填入的值後面留有自己的註解時，填入的值一律加上引號（`plain: {title} # the note` 會寫成 `plain: "lamp" # the note`）。
- 若工作資料夾中已追蹤的檔案使用 CRLF 換行，`check` 在 git 索引的同一個檔案路徑也保留 CRLF 時會回報。
- 如果 `check` 找到已追蹤的檔案，將其中的 CRLF 轉成 LF 後和 Git 索引完全相同，就會對整個資料庫資料夾回報一次 `checkout-crlf`。`check` 會檢查有變更的檔案，即使 Git 回報資料夾乾淨，也會抽查已追蹤的檔案。它會略過符號連結及經過符號連結的路徑、宣告為 `kind: excluded` 的路徑，以及 Git 屬性為 `eol=crlf` 的檔案。

  若要修復用 `core.autocrlf=true` 做的 checkout，先另行保存其他尚未 commit 的變更，包括已暫存的變更和未追蹤的檔案。接著到資料庫資料夾依序執行下列指令，第一個指令成功後才執行第二個。

  ```
  git rm --cached -r -q .
  git -c core.autocrlf=false -c core.eol=lf reset --hard -q
  ```

  清除索引後，Git 會從目前的 commit 重新建立已追蹤的檔案。執行 `git status --short` 和 `topictree check` 確認修復結果。換行變更應留在 commit 之外。
- **內部連結**在每次寫入和 checkin 時檢查，範圍是這次寫入的 Markdown 檔案：wikilink（`[[name]]`，可帶 `|別名` 或 `#標題`，或嵌入的 `![[file.png]]`）依檔名在整個資料庫裡找，不分大小寫，和 Obsidian 的解讀一致；Markdown 連結（`[文字](路徑)`）依相對於所在檔案的路徑，照 git 記錄的檔名精確比對。這次改動新弄斷的連結會讓寫入被拒，並指出檔案和行號；原本就斷的連結只給警告。改名或刪除會列出連到舊檔案的檔案：頁面要在同一次 checkin 裡改好連結才放行，紀錄（從不就地修改）只給警告。資料庫資料夾裡有、但還沒 checkin 的檔案算存在。帶 scheme 的連結（`https:`、`obsidian:`）、`#anchor` 部分和程式碼都不檢查。`topictree check --full` 只靠手動執行，在 `check` 之外再列出資料庫裡所有斷掉的內部連結、有多個檔案符合的 wikilink 名稱、大小寫差異，以及各種頁面中引用已被取代決策的行；同步和 push 的檢查從不執行它，所以它也找得到 TopicTree 之外的修改弄斷的連結。
- `topictree check --full` 另外把資料庫的索引（在 `.git/topictree/index/`，寫入時讀它而不讀每個檔案）和從每個檔案重建的索引比對，兩者不同時重建索引。`check --full` 只有在這兩項報告也沒有發現問題時，才印出 `No problems.`。寫入時若找不到索引，或索引是另一個版本留下的，就從每個檔案重建；除錯記錄（`TOPICTREE_DEBUG`，見下文）會用一行記下這件事，不會印出任何東西。
- `topictree check changes` 列出在 TopicTree 的指令之外改動了下列內容的 commit：紀錄、凍結的內文（已封存的內文，或 append 資料夾中檔案的先前文字）、add-only 資料夾裡的檔案，或把任務狀態改成已結案卻沒有補上條目；接著印出數量（`3 changes.`），並對列出的每種類型（`record`、`body`、`add-only`、`task`）各印一行 `fix <kind>:`，說明如何修復；`topictree scan` 指出 stdin 傳入的文字在哪裡符合拒收規則，但不印出符合的內容。

## Job 與腳本

- 在 job 的環境中設定 `TOPICTREE_JOB=<name>`，就會記下寫入是哪個 job 做的（紀錄裡的 `job:`、commit 裡的 `Job:`）。
- `topictree batch` 一次接受多筆寫入，從 stdin 每筆一行 JSON：`{"args": ["entry", "Q5"], "text": "Bought the hinges"}`，也就是指令的參數，以及它原本會從 stdin 讀的文字（空白行會略過）。它接受 `add`、`entry`、`update`、`checkbox`、`fix`、`refile`、`topic add|update|rename|merge` 和 `anchor`。這些寫入在資料庫資料夾的一個暫用 worktree（位於它的 git 資料夾裡）中依序執行，每一筆都是它自己的指令、經過它自己的檢查，並在那裡有它自己的 commit，那裡什麼都不 push。每一筆都通過時，資料庫資料夾的分支會移到暫用 worktree 的最後一個 commit，保留每一筆寫入的 commit，接著 push 一次；結束碼和單一寫入相同。不是有效 JSON、或指定其他指令的一行，會在任何寫入執行之前拒絕整個批次；被拒絕、或需要使用者確認（提案）的寫入，會以那筆寫入自己的拒絕訊息拒絕整個批次，並指出它在哪一行；被拒絕的批次不會在資料庫資料夾裡寫入任何東西（exit 1）。批次和一般寫入一樣從資料庫資料夾開始（先納入遠端的內容），並在資料庫資料夾的鎖之下落地；若期間有其他寫入移動了分支，或它變更的檔案有尚未 commit 的修改，就會被拒絕。`--dry-run` 執行同樣的步驟，印出每一筆寫入的結果和批次變更的檔案，不在資料庫資料夾裡寫入任何東西。一個批次只寫入一個資料庫：機器上有多個資料庫時，`--store <name>` 要給 `topictree batch` 本身，某一行自己給了 `--store` 會拒絕整個批次。尚未看過該資料庫目前規則的 Claude Code session，會在任何寫入執行之前被擋下一次。
- `TOPICTREE_LOCK_WAIT=<seconds>` 設定寫入或同步等待資料庫資料夾的鎖的時間（預設 30 秒）；逾時會印出固定的文字並以 exit 1 結束。
- `topictree sync` 的第一行用固定的文字說明結果（`sync: nothing to push`、`sync: pushed <n>`、`sync: re-applied <k>, pushed <n>`、`sync: no remote`、`sync: refused, <reason>`、`sync: stopped, <reason>`）。只有在有 push、重新套用或沒有東西可 push 的 sync fetch 到新的 commit 時，結果的文字之後才會接上 `; took in <n> commit(s)`，push 重試時多納入的 commit 也算在內（`sync: pushed 2; took in 1 commit`）；停下或被拒絕的 sync 不會回報這一項。
- `topictree find --json` 和 `topictree now --json` 各印出一份帶有 `version` 的文件；同一個版本內只會新增鍵。
- `topictree now --json` 和 `topictree now <topic> --json`（`--json` 放在主題前後都可以）印出一行的一份 JSON 文件：`"version":1`，接著是 `"form"`，`list` 或 `topic`。每個鍵都一定在，不適用時是 `null`、`false` 或 `[]`。`note:` 行（資料庫資料夾的更新）和資料庫問題的數量寫到 stderr，與上方「指令」中「提示印在哪裡」所說的一致；拒絕（例如不認得的主題）不印出文件（exit 1）；搭配 `--store all` 時 `--json` 會被拒絕：請指定一個資料庫。路徑相對於資料庫資料夾，用 `/` 分隔；預算 `TT_BUDGET` 不適用。
  - 兩種形式都有：`sync_stop`（和 `find --json` 給的一樣，或 `null`）、`pages_edited`（已修改但尚未 check in 的頁面）。
  - `list`：`groups`，按狀態排列。一個群組：`state`、`role`、`count`、`subgroups`、`items`、`not_due`。`role`：`first`（`todo`，或在 `todo` 不是資料庫的未完成狀態時，資料庫的第一個未完成狀態；依主要主題，每個未完成的核取方塊列在它的頁面下）、`waiting`（依 owner）、`monitoring`（到期的在前）、`deferred`（只列出到期的；`not_due` 是其餘的數量，在其他群組是 `null`）、`other`（其他未完成狀態）。設定沒有宣告的狀態排在最後，依名稱排序；名為 `waiting`、`monitoring` 或 `deferred` 的狀態用那個角色，連同它的子群組。一個子群組：`kind`、`name`、`count`、`items`。`kind`：`topic`（在 `first` 裡：一個主要主題，`name` 是該主題，沒有主題時是 `null`）、`ready`（waiting、沒有 owner、被已關閉的任務擋住）、`owner`（`name` 是 owner）、`no_owner`、`blocked`（等待 `blocked_by` 指名的項目）、`due`（deferred，`recheck` 日期已到）；除了 `topic` 和 `owner`，`name` 都是 `null`。`first` 和它的子群組的數字除了每個未完成的任務，也算進每個未完成的核取方塊，所以數字可能比項目多；有兩個 owner 的 waiting 任務會列在每個 owner 之下，所以子群組的數字加起來可能超過群組的數字。純文字標題計算任務數，並把同一任務的所有負責人合成一個等待群組。
  - `topic`：`alias`、`topic`、`conflicts`、`decisions`、`open_tasks`（`count`、`records`、`pages`）、`reviews`、`page`。`alias` 是 `null`，或帶到這裡的舊名稱：`kind`（`renamed` 或 `merged`）、`from`（所問的名稱）、`to`（顯示的名稱）。`topic`：`name`、`description`、`closed`（封閉樹的值）、`retired`、`level`、`under`、`no_home`（在主題樹中沒有掛在任何節點下的開放主題）、`no_home_value`（它指名但不在樹中的上層，照原文；沒有指名時是 `null`）、`also`、`names`、`was`。`retired` 只在封閉樹的值已停用時為 true，`topic list` 會將這類值標為 `[retired]`。`conflicts`：被不只一個決定取代的決定，各有 `id` 和 `replaced_by`。`open_tasks.records` 是這個主題中屬於紀錄的未完成任務，`open_tasks.pages` 是它的頁面中屬於未完成任務或有未完成核取方塊的，`open_tasks.count` 算這兩者中的未完成任務，加上這些頁面的每個未完成核取方塊；`reviews` 是這個主題中 `next_review` 日期已到的頁面。
  - 一列（任務、頁面）：`item`（`find --json` 為該項目寫出的物件，不含文字：它的 `text` 是 `null`；`item.amends` 是寫下的原始值，即使它沒有指到任何決定：指向一筆決定、修訂已套用，且沒有 `replaces` 時，文字形式才標出 `(amends X)`）、`title`（頁面的標題或紀錄的摘要行，檔案裡的原始文字）、`serial`（頁面的編號，也就是它型別為 `serial` 的欄位的值，在文字中顯示於標題之前；沒有時是 `null`）、`recheck_due`、`blocked_by_closed`（被已關閉的任務擋住）、`boxes_only`（只因為有未完成的核取方塊而列出：在 `first` 群組裡，或在主題下不是未完成任務的頁面）、`open_boxes`（`id`，頁面沒有 id 時是 `null`；原始的 `text`；`depth`：它位在幾個未完成的核取方塊之內）、`children`（列在它下面的任務）。決定只有 `item`、`title`、`statement`（第一個 `## ` 標題之前的文字）、`amended_by`、`newer_than_page` 和 `match`；待複查的頁面是一列再加上 `review_date` 和 `days_due`。在主題下，每一列最後是 `match`，說明它為什麼列在這裡：`kind` 為 `main`（歸在這個主題）、`below`（歸在它下面的主題，`topic` 是那個主題）、`also` 或 `detail`（經由它們連到這個主題；`topic` 是它的主要主題，或 `null`）、`inherited`（歸在上層主題的決定，`topic` 是那個主題：它繼承自的上層）。
  - `page`：`kind`、`path`、`error`、`error_path`、`template`、`checked_in`、`dirty`、`newer_decisions`、`newer_notes`、`text`、`marks`。`kind`：`none`（資料庫沒有頁面資料夾）、`not_plain`（路徑不是一般檔案；`error` 說明原因：`symlink`，路徑本身或途中的資料夾是符號連結；`not_a_file`，路徑存在但不是一般檔案；`not_a_folder`，途中的某一段不是資料夾；`error_path` 是那一段的路徑；其他種類時兩者都是 `null`）、`missing`（還沒有頁面；輸出指向 `help checkin` 裡的頁面格式時，`template` 為 true）、`shown`。`checked_in` 是最後一次 check in 的日期；`dirty` 只對有 check in 日期的頁面判斷：它有尚未 check in 的修改（從未 check in 的頁面即使修改過也是 `false`；`pages_edited` 列出每個修改過的頁面）；`newer_decisions` 和 `newer_notes` 是之後記下的數量（上層主題的決定也算，不論是否已被取代），沒有 check in 日期時是 `null`。`text` 是完整的頁面，無效的 UTF-8 會被取代。一個標記：`line`（從 1 起算；CR、LF 和 CRLF 各算一個換行；一行可以有兩個標記）、`kind`、`cites`、`date`、`days`。`kind`：`replaced_citation`（這一行引用 `cites` 裡的 id，各有它的 `problem`：`replaced`，被 `replaced_by` 取代；`not_in_force`，它修訂的決定已被取代；`not_a_record`，既不是紀錄也不是頁面）、`old_as_of`（它最舊的 "as of" 日期 `date` 已有 `days` 天，超過 90 天）。
- 資料庫資料夾可以和其他用一般 git 的寫入者共用：TopicTree 的 commit 只包含資料庫資料夾的 HEAD 加上它自己的變更，絕不會納入其他寫入者已 stage 或尚未 commit 的變更。

## 升級

`topictree upgrade` 會安裝最新的 release，取代你執行的程式。`topictree upgrade --check` 只說明是否有較新的 release，什麼都不寫。TopicTree 不會自己去找新版本：只有執行 `upgrade` 時才用網路，所以沒有網路的機器改用離線安裝（見上方「離線安裝」）安裝新版本。

升級一台機器之前，先閱讀該版本 Release 的說明。其中的升級步驟會寫出這個版本需要你做的事：要修正的設定、要修改的腳本、要清理的權限項目、要重新確認的指令（在你確認之前，排程 job 執行資料庫指令會留下提案並以結束碼 1 結束）。

`topictree upgrade` 依序做這些事：

1. **升級前檢查。** 對這台機器存著的每個資料庫，檢查是否有等待確認的提案、尚未 push 的 commit、中斷的寫入或同步，以及已 commit 但尚未寫進資料庫資料夾的檔案。有任何一項就停止升級，並說明是哪個資料庫、怎麼處理（`topictree status --store <name>` 列出提案：逐一確認或捨棄；`topictree sync --store <name>` 會 push 並完成同步）。讀不到提案資料夾也會停止，顯示為 `proposals waiting: unknown`。設定檔讀不到也會停止，因為它所列的資料庫無法檢查。`--force` 會略過它們繼續升級，但仍會列出；回退（升級到較舊的版本）和加了 `--backup` 的升級都會先備份設定檔，所以設定檔讀不到時 `--force` 略過不了：使用者先修好這個檔案，再執行一次指令。資料夾不存在、路徑不是資料夾、或不是 `init` 設定的資料夾的資料庫，會被點名，但不會擋下升級。
2. **下載並校驗。** 透過 HTTPS 從專案的 GitHub Releases 讀取該 release 的 `SHA256SUMS`，下載這個系統用的檔案，並以校驗碼核對：不相符的檔案，或下載到的是網頁，都會停止升級。校驗碼保證的是完整性，不是來源真偽：它證明檔案就是 release 列出的那一個，不證明是誰發布了這個 release。下載和 git 一樣，照單全收環境中的 proxy 與 TLS 設定（`HTTPS_PROXY`、`NO_PROXY` 等 proxy 變數，`SSL_CERT_FILE`、`SSL_CERT_DIR` 等 CA 檔）；它們不會改變校驗的內容，但環境指定的 CA 檔決定信任哪些伺服器。
3. **暫存。** 檔案完整寫到程式旁邊並執行一次，確認它就是要求的版本。
4. **備份**（加 `--backup` 時）：和 `topictree backup` 做的一樣（見下方「備份」）。備份失敗就停止升級。
5. **替換。** 新程式以一個步驟移到程式檔的位置。在這之前程式都沒有變：升級中途中斷會留下舊程式，下次升級會移除它留在旁邊的檔案。經由連結執行的程式，會替換連結指向的檔案。你無法寫入的資料夾裡的程式（由其他使用者安裝），或資料庫資料夾 `.git/topictree/` 裡的副本，會被拒絕，並指出安裝程式。經由本身是獨立檔案的短指令（Windows 上的硬連結）執行時，只有旁邊的 `topictree` 與短指令版本相同，才會替換它；版本不同（以其他方式升級後，仍留在舊程式上的短指令）會在下載任何東西之前被拒絕，並說明請直接執行 `topictree upgrade`。
6. **由新程式收尾。** 新程式會把自己複製給每個資料庫資料夾的 hook 使用；Claude Code 已設定到什麼程度，就照那個程度設定它；在 Windows 上更新短指令。Claude Code 的 `settings.json` 裡有 TopicTree 的任一權限項目時（在 `allow`、`ask` 或 `deny` 裡都算），完整執行 `topictree setup claude`（skill 與權限項目）。沒有這樣的項目，但 Claude Code 的 `skills/` 資料夾裡有 TopicTree 寫的 skill 時，執行 `topictree setup claude --skills`：更新 skill，不加入任何權限項目，並列出沒有加入的項目，附上能加入它們的 `topictree setup claude`。兩者都沒有時，Claude Code 維持原樣，升級絕不加入沒人要求的東西，並說明用 `topictree setup claude` 可以設定。無法更新的資料庫，會附上能處理它的 `topictree init --store <name> --host <name>`。替換之後有任何失敗，都會印出手動完成的步驟，指令以結束碼 1 結束。

一台機器同一時間只能執行一個升級。`--version <X.Y.Z>`（或 `vX.Y.Z`）改裝該版本而不是最新版，也可以重裝目前執行的版本。

**由助手或 job 執行時。** 在助手的 shell 或 job（`TOPICTREE_JOB`）裡，`topictree upgrade` 不替換任何東西。它執行檢查、讀取 release 的校驗碼、留下一個升級提案，並以結束碼 1 結束：印出 `topictree: proposed u<12 個十六進位數字>`、確認時要給的文字，其中寫出兩個版本（較舊的版本以 `downgrade` 開頭；給了 `--backup` 或版本較舊時，結尾加上 `, making a backup first`，因為回退一定先做備份；給了 `--force` 時，結尾加上 `, past the before-upgrade checks`），以及確認它的指令。要更新 TopicTree 時，助手執行 `topictree upgrade`，再把提案拿給你看。`topictree confirm <id> '<text>'` 會重新下載那個版本、以提案記下的校驗碼核對，並再做一次檢查；release 以不同內容重新發布，或程式說它是另一個版本時，提案會被捨棄。這個提案屬於整台機器，不屬於某個資料庫：它存在設定資料夾的 `proposals/` 裡，一次只有一個（新的會取代舊的），不論機器上有幾個資料庫，`confirm`、`discard` 和 `status <id>` 都找得到它。`topictree status` 會列出它；已無法再執行的提案（見下列情形），該行會註明這點，並指出可用 `topictree discard <id>` 捨棄它。由另一個版本建立的提案、目標版本比 0.13.0 舊的提案，或目標版本不比目前新、又不是用 `--version` 指定的提案，會在確認時被捨棄。在自訂指令裡只能執行 `--check`。

**Windows。** 只有部分支援。執行中的程式無法覆寫，所以先改名到旁邊（`topictree.exe.old`；那個名稱仍在使用中、或是你自己的檔案時，改用下一個可用的名稱，最多到 `topictree.exe.old-20`；全都被占用時，升級會停止，程式不變），之後的 `upgrade` 或 `status` 會移除它。經由短指令執行的 `tt upgrade` 會替換 `topictree.exe`（版本相同時，見步驟 5），仍指向舊程式的短指令會被更新。把新程式移入最多嘗試 5 次、每次間隔 100 ms，因為防毒程式可能會短暫占用剛寫好的檔案；仍然失敗時，舊程式會放回原處（同樣重試），程式不變。如果連放回也失敗，指令會說明 `topictree.exe` 已不存在，以舊程式實際的名稱指出它（`topictree.exe.old`；那個名稱已被占用時是 `topictree.exe.old-N`），並說明把它改名回 `topictree.exe`，附上 cmd 或 PowerShell 用的指令（`move "<舊程式>" "<topictree.exe>"`，兩者都寫出完整路徑），或在 Git Bash 中執行安裝程式。發生失敗時，指令會印出手動完成的步驟：安裝程式、`topictree setup claude`（Claude Code 裡有 TopicTree 的權限項目，或無法判斷時）或 `topictree setup claude --skills`（只有 TopicTree 的 skill 時），以及每個資料庫的 `topictree init --store <name> --host <name>`。

升級之後，`topictree version` 會顯示新版本；執行 `topictree check`，並完成 Release 其餘的升級步驟。寫入這個資料庫的每台機器都要升級：尚未升級的機器，可能在升級前都不再接收遠端的內容。

**不用 `topictree upgrade` 時**（程式沒有這個指令、重新執行安裝程式（見 README 的「安裝」），或手動替換程式）：先做檢查會做的事。執行 `topictree sync`，再執行 `topictree status`（機器上有多個資料庫時加 `--store all`），逐一確認或捨棄等待中的提案；把資料庫資料夾裡你自己的手動修改 check in（`topictree checkin <path>`）或還原；執行 `topictree check`，這樣就容易分辨哪些是新版本才回報的問題。舊版本提出的指令提案，升級後可能因為格式過舊被拒絕：這時捨棄它，請助手或 job 重新執行該指令。替換程式之後，在使用 Claude Code 的機器上執行 `topictree setup claude`（安裝程式只更新 skill）。如果 `topictree status` 指出資料庫資料夾的 hook 執行的是另一個版本，或在 Windows 上短指令仍執行舊程式，再執行一次 `topictree init --dir <folder> --host <name>`；對已設定好的資料庫資料夾重新執行是安全的。

**回到舊版。** `topictree upgrade --version <X.Y.Z>` 指定較舊的版本就是回退，最多回到 0.13.0（更舊的版本會被拒絕，並附上安裝該版本的安裝程式指令）。回退一定先做備份。先判斷 Claude Code 裡有 TopicTree 設定的哪些部分，方式和升級的步驟 6 相同。除非兩者都沒有，替換之後 TopicTree 寫在 Claude Code `skills/` 資料夾裡的 skill 資料夾會被移除（備份裡有它們），因為較舊的 `setup claude` 會保留較新版本寫的 skill；之後由裝上的版本寫入自己的 skill。是符號連結的 skill 資料夾會原樣保留並被點名，附上較舊版本保留它時該怎麼做。回退到 0.14.0 或更新的版本，收尾方式和升級相同；Claude Code 原本只有 TopicTree 的 skill 時，收尾的執行在 skill 移除後找不到 skill，會說明 Claude Code 尚未設定，接著回退再執行裝上版本的 `setup claude --skills`，寫入它的 skill。回退到 0.13.x 時，因為它只讀舊的 `key=value` 設定檔，也沒有收尾的執行：

1. 替換之前，設定檔會寫成 0.13 的格式。旁邊還有其他資料庫時，store main 以它的名稱寫入（`store.main=`），讓 0.13 能用 `--store main` 選到它，也能把它當成主要資料庫；它是機器上唯一的資料庫時，則像 0.13 當初那樣寫成沒有名稱的資料庫（`store_dir=`）。每個資料庫的 `confirm_commands`、`[log]` 的鍵和註解行在那個格式裡沒有位置，會被略過並說明（註解行說明行數）；store main 是唯一的資料庫時，它的短指令也會被略過並說明，因為 0.13 不給沒有名稱的資料庫自己的短指令：這個字仍然保留（在 Windows 上，它的檔案會和其他短指令一起更新），執行時就是 `topictree`，和 `tt` 一樣會用到 store main；原本的檔案保留為 `backups/config-before-downgrade`（之後的加上 `-2`，依此類推）。如果接著替換失敗，程式不變，設定檔會還原成原本的內容；如果這段期間另一個 TopicTree 呼叫又把設定檔寫成分段格式，就保持原樣並說明（備份保存回退之前的檔案）。設定檔無法還原時，指令會附上錯誤說明：它可能是 0.13 的格式，而備份保存回退之前的檔案；先查看設定檔，再決定是否用備份覆蓋它。在 Windows 上，如果舊程式無法放回原處，指令會如上所述說明。
2. 替換之後，由目前這個版本把 0.13 的程式交給每個資料庫資料夾的 hook，讀回每個資料庫的版本戳記，並點名仍停在其他版本的資料庫，附上能修正它、0.13 程式接受的 `init`（`topictree init --store <name> --host <name>`；只有在機器上唯一存下的資料庫是 store main 時才用 `topictree init --dir <folder> --host <name>`，0.13 會拒絕與其他資料庫並存的 store main 用 `--dir`，也拒絕 `topictree.yaml` 所寫名稱與存下的名稱不同的資料庫用 `--dir`）；資料夾不見了的已儲存資料庫也會被點名，附上資料夾回來後要執行的那個 `init`，以及把它移除的 `deinit`；在 Windows 上更新短指令，並指出要手動刪除的舊程式（0.13 不會移除它）；最後，依移除 skill 資料夾之前 Claude Code 裡有的東西：有 TopicTree 的權限項目時，執行 0.13 程式的 `setup claude`；只有 TopicTree 的 skill 時，執行 0.13 程式的 `setup claude --skills`；兩者都沒有時，Claude Code 維持原樣，並說明用 `topictree setup claude` 可以設定。

用其他方式（安裝程式）回到 0.13 之後，把 `backups/config-before-0.14.0` 還原成設定檔，再手動重做之後的變更；或重新安裝 0.14.0 或更新的版本，改用 `topictree upgrade --version 0.13.<z>`。回退之後再安裝 0.14.0 或更新的版本，不會把回退時略去的設定帶回來；它們在 TopicTree 設定資料夾的 `backups/config-before-downgrade`（之後的備份加 `-2` 等）裡，要的就手動複製回去。

## 備份

`topictree backup` 把這台機器的 TopicTree 檔案複製到設定檔旁 `backups/` 裡以日期時間命名的資料夾（當地時間，`<yyyy>-<mm>-<dd>-<hhmmss>`；同一秒做兩份時加上 `-2`，依此類推）。它不需要資料庫，助手執行時不必詢問。

- **複製什麼：** 設定檔、`chat.yaml` 和本機 `commands.yaml`（各自存在才複製），以及 TopicTree 裝在 Claude Code 設定資料夾裡的 skill 資料夾，放在備份的 `skills/<name>/`。skill 資料夾裡的符號連結不會被跟隨；指令會點名並略過它。有無法讀取的檔案或資料夾時，備份會停止並指出路徑，不會做出備份。設定檔、`chat.yaml` 或 `commands.yaml` 的路徑上有東西、卻不是檔案（例如是資料夾）時，備份同樣會停止；回退一定先做備份，所以回退也會停止。TopicTree 的 skill 記錄（`skills/topictree/.sources`）若是連結、無法讀取或不是有效的 JSON，備份也會停止。`logs/` 和 `backups/` 本身絕不複製。資料夾只有使用者本人可用（權限 0700，檔案 0600，有執行位元的檔案為 0700）。
- **保留最近三份。** 新備份完成後，預設位置只保留修改時間最新的 3 個日期資料夾，刪除更舊的。`config-before-0.14.0` 這類檔案，以及名稱不是日期時間的資料夾，絕不動。檔案、內容和執行位元都與最新一份相同時不會再做一份，而是指出那一份（兩種情況結束碼都是 0）。在助手的 shell 或排程工作（job）裡執行的備份不刪除任何東西：較舊的備份和留下的 `.partial` 都會保留，直到你自己執行 `topictree backup`；留下的日期資料夾超過三個時，指令會說明這件事。
- **`--dir <folder>`** 把日期資料夾放到別處：必須是絕對路徑，不在 git 工作樹裡，經由符號連結進入也不行（機器設定不該進到儲存庫），也不在預設的 `backups/` 資料夾或 Claude Code 的 `skills/` 資料夾裡。那裡絕不刪除任何東西，留下的 `.partial` 也一樣，所以要不要清理由你決定。
- 備份先寫成 `<name>.partial`，完成後才改名；被中斷的執行在預設位置留下的 `.partial`，下次在那裡備份時若已超過一小時會被移除。

沒有還原指令。要還原，把需要的檔案從日期資料夾複製回設定資料夾（`config`、`chat.yaml`、`commands.yaml`），skill 資料夾複製回 Claude Code 的 `skills/`，再執行 `topictree setup claude`。如果設定資料夾放在 dotfiles 儲存庫裡，請排除 `backups/` 和 `logs/`。

## 讓機器離開資料庫

`topictree deinit` 讓機器離開一個資料庫；在有多個資料庫的機器上，用 `--store <name>` 指名是哪一個。每次執行時 Claude Code 都會詢問使用者（它的詢問項目）。

1. 只要資料庫資料夾裡還有刪掉它就會遺失的東西，它就會拒絕，什麼都不變更：還沒推送的 commit、等待中的提案、`resolve` 擱置的 commit、中斷的寫入或同步、資料庫資料夾裡沒有 commit 的修改、有 commit 不在遠端任何分支上的分支（包括還沒推送的 pull request 分支）、git stash（在資料庫資料夾或 worktree 裡），或是有沒有 commit 的修改、或有 commit 不在遠端任何分支上的 worktree。刪掉資料夾會遺失什麼無法判斷時，它也會拒絕：這些東西裡有讀不到的（資料夾、分支、worktree 或資料庫資料夾本身），或 git 讀不出來的 git stash，或 `<store folder>.worktrees/` 裡、或其中放著 worktree 的資料夾裡，有 git 沒列為這個資料庫 worktree 的資料夾（資料庫和它的 worktree 一起搬走了，git 的紀錄還指著舊的位置，或 worktree 的資料夾被手動改了名）。訊息會逐一指出，附上 git 或系統給的原因。`topictree status` 和 `topictree worktree list` 列出的是已算出來的（stash 除外，要用 `git -C <store folder> stash list` 看）；無法判斷的，`status` 有些會顯示為 `unknown`（提案、pull request 分支、擱置的版本、中斷的寫入、還沒推送的 commit），`deinit` 的訊息則會指出擋住它的。已算出來的，要先逐一推送、確認或捨棄、重做後丟棄，或 check in，每個 stash 則套用、check in 後丟棄，或直接丟棄。無法判斷的，由使用者讓它能讀，或把要留的從資料庫資料夾和 `<store folder>.worktrees/` 複製出來（git 沒列出的資料夾，複製出來後再刪掉），把資料庫資料夾移開，再執行一次 `deinit`，訊息裡也是這麼說的。等待使用者合併的 pull request 分支已經在遠端，不會擋住它。
2. 它把這個資料庫從 TopicTree 的設定檔拿掉（如果它是主要資料庫，連同 `primary` 那一行），並移除它的短指令、它的 skill `skills/topictree-<name>/`、其他 skill，以及它在 Claude Code `settings.json` 裡的權限項目：它路徑的 `Read`、`Edit` 和 deny 項目，以及它短指令的項目（連同它連結的 deny 項目），修改前先備份檔案。最後一個資料庫執行 `deinit` 時，也會移除共用的權限項目（`Bash(topictree *)`、指令的詢問項目、本機 `commands.yaml`、TopicTree 設定檔和 `chat.yaml` 的詢問規則，`proposals` 資料夾和 token 檔的 deny 規則、`upgrade --finish` 的詢問規則，以及程式檔和 `tt` 連結的 deny 規則）、共用的 skill `skills/topictree/` 和 `tt`。之後再執行 `setup claude` 會重新加入權限項目。從多個資料庫變成只剩一個時，執行 setup，以單一資料庫的名稱配置安裝剩下的政策與其他 skill。
3. 它不刪除任何資料夾，並印出留給使用者的事：先看沒看過的東西（git 忽略的檔案、手動放進 `<store folder>.worktrees/` 的檔案，以及資料夾已不在的 worktree 上沒有分支的 commit，`git -C <store folder> worktree list` 會把它標為 prunable 或 locked，直到 git 清掉它的紀錄為止，git 過一段時間會自己清；之後 `git -C <store folder> fsck` 會把那些 commit 列為 dangling commit，可能還有別的）。TopicTree 不再使用資料庫資料夾、它的 worktree 資料夾 `<store folder>.worktrees/` 和金鑰資料夾 `<store folder>.key/`：確認裡面沒有漏掉要留的東西之後，把還在的刪掉，並在機器離開你手上之前做完。找不到 TopicTree 設定過的資料庫資料夾時，它會直說：那裡和 worktree 資料夾都沒有看過，先把要留的複製出來。在 GitHub 上，從 repository 的設定移除這個資料庫資料夾的 deploy key。等待使用者合併的 pull request 會留下來，由使用者在 host 上合併或關閉（`topictree pr drop topictree/<id>` 只是讓資料庫資料夾忘掉這個分支）。

先手動刪掉的資料庫資料夾，`deinit` 一樣會把它從設定檔和 Claude Code 的設定裡拿掉。之前搬移過的資料庫資料夾，會留下舊路徑的 `Read` 和 `Edit` 的 `allow` 項目：由使用者從 `settings.json` 移除（助手不修改這個檔案），或把備份 `settings.json.topictree-backup-<date>-<time>` 複製回去；備份保存的是當時的檔案，所以複製回去會丟掉之後所有的變更，不論是不是 TopicTree 做的。

## 使用紀錄與除錯紀錄

使用紀錄預設關閉，要由你手動打開：在 TopicTree 設定檔的 `[log]` 下加上 `usage = on`。沒有任何指令會寫這一行。沒有這個段落、沒有這個鍵、`off` 或其他任何值，都是關閉。這個開關在每次呼叫開始時讀一次。

使用紀錄開啟時，`topictree status` 會印出 `usage log: on (<紀錄檔>)`。值無效時，使用紀錄狀態的那一行會列出該值和設定檔。`topictree status --json` 的 `usage_log` 欄位提供實際生效的設定。關閉期間，`topictree init` 和不帶選項的 `topictree setup claude` 最後會多印一行，以 `usage log: off.` 開頭，並說明要在這台機器上保留紀錄，就在設定檔（行內會寫出它的路徑）的 `[log]` 下加上 `usage = on`。紀錄打開時、`setup claude --check` 或 `--skills`，以及升級或回退收尾時做的設定，都不會印這一行。

打開時，你或助手的每次呼叫都會在設定檔旁的 `logs/usage.log` 加一行。資料夾只有你本人可用（0700），檔案也是（0600）。檔案到 1 MiB 時改名為 `usage.log.1`（取代較舊的那份），再開始新的檔案。這份紀錄不會傳送到任何地方：TopicTree 沒有為它寫任何網路程式。

每一行是一個 JSON 物件，固定有下列所有的鍵，依這個順序：

- `t`：當地時間，含秒數和時區位移。
- `v`：TopicTree 的版本。
- `cmd`：指令字（只打 `topictree` 時是 `help`）；使用者定義的指令，在 TopicTree 於資料庫裡找到它之後，記它的指令字；第一個字是其他任何東西（打錯的字、頁面名稱）時記成 `unknown`。
- `flags`：這次呼叫給的選項名稱，以指令說明列出的為準（`--json`、`-w`）；以 `--name=value` 給的只記名稱；呼叫給了 `--store` 時記 `--store`（資料庫的短指令不用它就指名了資料庫，不記）；有 `--` 時記 `--`。最多 32 個。使用者定義的指令和 `unknown` 一律是空的。
- `store`：這次呼叫使用的資料庫名稱（沒有已儲存資料庫指到的資料夾記成 `main`），`--store all` 記成 `all`，沒有選定資料庫時是空的。
- `caller`：你自己在資料庫裡執行 git 指令（不是經由 `topictree git`，它的 hook 屬於那次呼叫），git 為它執行的 hook 是 `hook`，設了 `TOPICTREE_JOB` 是 `job`，助手的 shell 是 `assistant`，其他是 `user`。
- `session`：助手 session 的 id（Claude Code 的，沒有時用 Codex 的），只有在它只由英文字母、數字、`-` 和 `_` 組成、最多 64 個字元時才保留；否則是空的。
- `depth`：直接呼叫是 0，使用者定義的指令發出的呼叫是 1，依此類推。
- `code`：結束碼。`ms`：這次呼叫花的毫秒數。
- `kind`：呼叫停下的原因，用固定的字（`refused`、`usage`、`locked`、`pending`、`proposal-dropped`）；結束碼 0，以及使用者定義指令自己的結束碼，都是空的。`rules` 即使讀不到也以 0 結束，這時記下讓它停下的原因。
- `proposal`：這次呼叫是否留下提案。`git`：它啟動了幾個 git 行程。`index`：它是否重建了資料庫的索引檔。

一行裡絕不會有：引數的值、路徑、頁面或主題名稱、`--store` 後面打的但沒有對應已儲存資料庫的名稱、TopicTree 印出的訊息，或任何從標準輸入讀到的東西。一個值只有在正好是該指令的某個選項名稱時才會記下。

每次呼叫一行：TopicTree 自己再執行自己時（`--store all` 時每個資料庫各一次、被拒絕後查看其他資料庫、`batch` 的每筆寫入、升級的收尾執行、git 為 TopicTree 自己的 commit 和 push 執行的 hook），只有你發出的那次呼叫會寫一行：設了 `TOPICTREE_INTERNAL` 的呼叫不寫任何一行，也不印除錯紀錄自己的任何提示（由呼叫它的那次呼叫印），TopicTree 會為它自己的執行設定這個變數。`topictree chat` 不寫。被強制結束的呼叫不會留下任何一行。這一行寫不進去時（`logs` 是一個檔案、資料夾唯讀、磁碟已滿）就略過：指令印出的內容、結束碼和寫入的東西，都和紀錄關閉時一樣。

**讀它：`topictree usage`。** `topictree usage` 會整理使用紀錄（先讀 `usage.log.1`，再讀 `usage.log`）；它不需要資料庫，也不會打開紀錄。它以純文字印出：這些行涵蓋的期間和呼叫次數；每個指令的呼叫次數、`ms` 的中位數與最慢的一次（呼叫次數為偶數時取中間兩個裡較小的）和平均 `git`（一位小數）；依 `kind` 和 `caller` 分類的拒絕；依 `caller` 分類的非 0 結束碼；依資料庫分類的呼叫；以及最近十個 session 的呼叫、提案、拒絕、重複的拒絕（同一個指令連續兩次因同樣的原因被拒絕）和 `help` 呼叫。指令表和資料庫表各列出呼叫最多的 30 列（呼叫次數相同時依名稱排序）；被略過的列會在表下以一行數出（`and 4 more commands`），就像 session 清單只列最近十個。只打 `topictree`，以及查不到東西的 `help`，都以 1 結束，只算作呼叫和 `help` 呼叫，不算拒絕，也不算非 0 結束碼。不是使用紀錄行的行（不是帶 `cmd` 文字的 JSON 物件，或超過 16 KiB）會略過，合起來以一個數字回報，指令仍以 0 結束。被強制結束的呼叫不會留下任何一行，摘要會這樣說明。紀錄關閉而且沒有檔案時，它印出關閉那一行，以 0 結束：

```
usage log: off. To keep one on this machine, add usage = on under [log] in <the config file>; topictree usage shows what it holds.
```

紀錄打開但還沒有記下任何呼叫時，它會這樣說明。

指令或資料庫名稱含有全形字元時，摘要表格的數字仍會靠右對齊。

**轉寄它：`topictree usage --no-names`。** 摘要裡有你的資料庫名稱、使用者定義的指令和助手的 session。加上 `--no-names`，它們改以 `store-1`、`command-1`、`session-1` 等顯示，依在紀錄中第一次出現的順序編號，同一個名稱永遠是同一個標籤，所以這段文字可以轉給別人。內建的指令字、`unknown` 和 `all` 照原樣保留。它也不會印出紀錄所在的資料夾；還沒有記下任何呼叫時，也不印設定檔的路徑（改寫成 `<the config file>`）。

**清除它：`topictree usage --clear`。** 它會移除 `logs/` 裡的 `usage.log`、`topictree-debug.log`、它們的 `.1` 檔和鎖檔，並列出移除了哪些；不接受其他選項。`TOPICTREE_DEBUG=<file>` 指到的檔案絕不會移除。確實執行了的清除不寫自己的使用紀錄行；被拒絕的清除則和其他拒絕一樣寫一行。在助手的 shell 和排程工作（job）裡會被拒絕（結束碼 1）：助手可以不經詢問就執行 `topictree`，卻不能執行 `rm`，所以這個拒絕讓清除仍然受助手自己「移除檔案」的權限提示把關。這並不能阻止的事：助手可以讀兩份紀錄，也可以用它被允許執行的一般 shell 指令改動或移除它們，就像它能處理你的其他任何檔案一樣。

這個檔案和你的其他檔案一樣：助手可以讀它，也能用它被允許執行的 shell 指令修改或刪除它。把它當成 TopicTree 使用情形的紀錄來讀，而不是證據。

**單次呼叫的除錯紀錄：`TOPICTREE_DEBUG`。** 想看某一次呼叫做了什麼，就在設了這個變數的情況下執行它：`TOPICTREE_DEBUG=1 topictree status`。內容寫到設定檔旁的 `logs/topictree-debug.log`（資料夾和檔案權限與使用紀錄相同，只有你本人可用；到 1 MiB 時改名為 `topictree-debug.log.1`）。這個變數只在呼叫開始時讀一次；沒設或是空值時，什麼都不寫、什麼都不開。`1` 和絕對檔案路徑以外的任何值，會在標準錯誤印出一行 `topictree: TOPICTREE_DEBUG takes 1 or an absolute file path; no debug log is kept for this call`，呼叫照常執行，就像沒設一樣。它沒有對應的設定：在你的 shell 裡設了這個變數的期間，發出的呼叫都會記錄；`topictree chat` 開啟的 session 不會繼承它。

`TOPICTREE_DEBUG=<絕對檔案路徑>` 改寫到你指定的檔案，而打錯的路徑永遠不會改到你的檔案。只有下列條件全部成立時才會使用這個檔案；否則上面那一行的結尾會加上原因，而且什麼都不寫：

- 這次呼叫不是來自助手的 shell 或 job（那裡只接受 `1`，所以助手的 `topictree` 呼叫無法被拿來附加內容到它選的檔案，例如 git hook 或設定檔）；
- 路徑是不含 `..` 的絕對路徑（重複的分隔符號視為一個），它本身和通往它的資料夾（連結也算）都沒有一個叫 `.git`；
- 它的資料夾已經存在（不會建立資料夾），而且這個路徑不是符號連結，也不是有第二個名稱的檔案（硬連結）；
- 檔案還不存在，或第一行是「# topictree debug log」（TopicTree 建立檔案時寫的那一行）。

指定的檔案絕不會被改名：到 1 MiB 時 TopicTree 就不再寫入，並以一行說明。這個檔案由你自己刪除；`topictree usage --clear` 不會動它。

每一行是 `<含毫秒的時間> <pid> <call id> <種類> <其餘內容>`；call id 是 8 個十六進位數字，同一個行程的每一行都相同。超過 16 KiB 的行會被截斷，以 `…` 結尾。種類有：

- `start`：版本和這次呼叫的引數（JSON 陣列）。
- `env`：每個名稱以 `TT_` 或 `TOPICTREE_` 開頭、有設定的變數，寫成 `NAME=value`，排序後成為 JSON 陣列。
- `git`：每次執行 git，它的引數（JSON 陣列）、`ms=` 花的時間和 `exit=` git 自己的結束碼；失敗時加上 `stderr=`，即 git 在標準錯誤印出的第一行（`topictree git` 的輸出直接到你的終端機，這裡是空的）。
- `phase`：呼叫的某個階段和它花的時間：`setup`（找到並檢查資料庫資料夾）、`index`（只在重建資料庫的索引檔時）、`scan`（寫入紀錄或 check in 頁面時，以拒收規則檢查文字）、`check`（`topictree check`）和 `push`。
- `index`：自成一種的行，和名為 `index` 的 `phase` 行不同：它說明資料庫的索引是從每個檔案重建的，並在括號裡寫出原因（例如 `none was kept` 或 `it cannot be read`），每次呼叫一次。`phase` 的 `index` 行只記重建花了多久。
- `end`：結束碼、與使用紀錄相同的 `kind`，以及呼叫結束時的訊息（指令印出自己的停止行後自行以結束碼 1 停下時為空，例如停下的 `sync` 或提案）。

一次呼叫啟動的執行都會繼承這個變數，寫到同一個檔案，各自有自己的 pid 和 call id：git 執行的 hook、`batch` 的每筆寫入、`--store all` 的各次執行，以及使用者定義的指令發出的 `topictree` 呼叫。TopicTree 自己的執行會寫除錯行，但不寫使用紀錄行。

除錯紀錄是私密的。裡面有你的引數、路徑、頁面名稱和訊息；資料庫的遠端位址（git 和 push hook 拿到的樣子）；git 出錯時印出的第一行；以及你的 shell 裡每個名稱以 `TT_` 或 `TOPICTREE_` 開頭的變數和它的值。寫在 URL 裡的使用者名稱、密碼或 token（`https://user:token@host/…`）在檔案裡會換成 `***`，但 token 仍可能出現在別處，例如某個變數的值：不要把這個檔案原封不動傳給任何人。它不會被整理成摘要（`topictree usage` 不讀它），也不會傳送到任何地方。寫不進去時，標準錯誤會印一行說明，每次呼叫只印一次，呼叫照常進行，就像沒設一樣。

## 執行成本

- **Session 開始時（Claude Code，執行過 `topictree setup claude`）：** Claude Code 會列出已安裝的 skill 描述。使用 skill 時載入 `SKILL.md`，並在遇到對應情境時讀取連結的政策與參考檔。
- **讀取指令：** 讀取資料庫資料夾；不連網路，除非上次 fetch 已超過一分鐘（這時 fetch 一次）。
- **寫入指令：** 一次 fetch、一次 commit、一次 push。它在變更前後各讀一次資料庫，pre-commit hook 和 push 前的檢查會再讀；讀取的時間隨紀錄數增加，而拒收規則的掃描只涵蓋之前沒掃過的文字。
- 不呼叫模型，沒有背景行程，兩次呼叫之間什麼都不執行。
- 在一台 Linux 機器上量測（10 核心的容器），遠端在同一顆磁碟上（不含網路時間）：讀取（`now`、`find`、`check`）在幾十筆紀錄時約 35 毫秒、2,000 筆時 0.25 秒、10,000 筆時 1.1 秒；寫入分別約 0.2 秒、0.4 秒和 1.1 秒。

## TopicTree 保證什麼

- 它不會變動任何沒有經過 `topictree init` 設定的 repo。
- 寫入在寫下任何東西之前就先檢查，被拒絕時什麼都不會留下。
- 紀錄只能新增（除非資料庫把紀錄資料夾設為 `write: edit`）：只有使用者確認的修復能改變一筆紀錄，只有標記為測試的紀錄才能移除。不會改變任何東西的任務寫入，什麼都不寫。
- id 和時間依資料庫的時區、在資料庫資料夾的鎖之下產生；紀錄或頁面已經用過的 id 永遠不會再發出。
- 每個資料庫資料夾一把鎖，由作業系統在行程結束時釋放，所以絕不會殘留，也絕不會從仍在執行的持有者手中被搶走。
- 中途被終止的呼叫，會由下一次寫入依照記錄進行中寫入的日誌完成或復原。簽入若在 commit 之前被終止，檔案會保持你修改後的樣子，仍待簽入。寫入已經 commit、檔案還沒放進資料庫資料夾時，會把那次寫入拿掉的手動 commit 或簽入都會被拒絕；下一次寫入或 `topictree sync` 會把檔案放好，如果你在這段期間改過檔案，就保留你的版本，並警告它可能少了已 commit 的內容。被終止的呼叫留下的紀錄如果不再通過檢查，或在 `topic rename`、`topic merge` 被終止後有人改過，檔案會留著、不會 commit；`topictree status` 會列出它。你在被終止的呼叫所寫的檔案裡暫存（`git add`）的修改，如果已經不在磁碟上，會留在暫存區，下一次寫入會指出它。資料庫資料夾裡還有你自己的合併或衝突沒處理完時，被終止的同步不會繼續完成：先結束合併，再執行 `topictree sync`，它會指出還剩下的步驟。已確認的寫入如果在 commit 之前被終止，提案會留著。
- 每個 commit 只看 `git log` 就能讀出做了什麼、對什麼做，如資料 repo README 的「Commit messages」所述（除非資料庫設定了 `trailers: false`）。
- TopicTree 的資料庫寫入只在資料庫資料夾設定的分支和它自己的分支上執行。TopicTree 從不改寫已 push 的 commit，從不強制 push，並在遠端分支被改寫時停下。
- 不會降級：舊版本的呼叫（在更新前就開始的 session）不會動資料庫資料夾裡較新版本的程式。
- 它拒絕處理格式比它認得的更新的資料庫，以及設定裡沒有寫 `format: 3` 的資料庫（「設定一台機器」列出仍可執行的指令）。

已知的限制：

- 區分使用者的 commit 和助手的 commit，依據的是作者 e-mail 和用於識別助手 shell、job 和繼承呼叫來源的環境變數；這不是安全邊界。`git commit --no-verify` 和 `git push --no-verify` 會跳過 hook，而 git 在快轉合併、cherry-pick、rebase 或 revert 時不執行 commit hook；這類 commit 在 push 前只依作者 e-mail 判斷，所以在 git 身分是使用者本人的機器上，它會被當成使用者的 commit 通過。（TopicTree 在助手執行時做的 worktree commit 帶有助手的身分，所以不在此列。）因此助手不在資料庫資料夾裡執行任何會改變資料庫資料夾的一般 git 指令；skill 裡寫明了這一點。
- 確認是在做 commit 時辨認的：跳過 hook 的 commit，在 push 前不會被抓出是未經確認的。
- TopicTree 自己的 push 會在 `TOPICTREE_PUSH_CHECKED` 裡寫明它檢查過的範圍；把這個變數設成剛好那段範圍的 push，hook 不會再檢查，和 `--no-verify` 一樣。`.git/topictree/scan-cache` 裡的掃描結果，能寫入資料庫資料夾 git 資料夾的人都改得動，hook 從那裡執行的程式副本也一樣。`setup claude` 會禁止 Claude Code 的編輯工具修改那個資料夾（以及每個 worktree 的 `.git`）；子行程和其他助手不在這條規則的範圍內。
- Claude Code 對 `topictree confirm` 的 ask 規則，只比對直接寫成 `topictree confirm …` 的呼叫；用別的寫法（用路徑執行程式、指令字放在變數裡、腳本檔）不會被比對到。`confirm` 仍會拒絕不是這個變更的文字；剩下的只能靠使用者的注意。
- 密碼標籤後的值，如果後面還接著一個字就會放行（「password: … for the card」），因為這樣的句子讀起來像一般文字；不含數字的值也會放行；這些規則認得常見的金鑰和 token 格式，但不是每個服務的格式都認得。
- 名稱以 `TT_` 開頭的變數（`TT_TEST_NOW` 之類）是測試套件的開關，以及程式為自己的子行程設定的變數；它們會改變一次呼叫的時鐘、資料庫資料夾和其他限制，請勿使用。
- GitHub 的 SSH 主機金鑰是內建的；如果 GitHub 更換主機金鑰，在 TopicTree 更新之前，用資料庫資料夾的金鑰的 push 都會因主機金鑰錯誤而失敗。
- 電話、身分證號碼和地址的規則只依少數國家的格式；這些規則會放行模稜兩可的形式（單獨的數字只有緊鄰說明它是電話或身分證號碼的字時才算），所以什麼該擋在資料庫外，仍需要判斷。
- 在有日光節約時間的時區，於重複的那一小時寫入的紀錄可能排序錯誤。
- 種類範本的 frontmatter 不是有效 YAML、沒有結尾的 `---` 行，或範本不是文字檔、對頁面來說太大、位在 TopicTree 不讀取的路徑，或無法讀取時，`check` 不會回報上面說的 ` #` 問題；同時也是頁面的範本，仍會有頁面的問題。
- `topictree pr` 在 GitLab 上依照 glab 文件中的選項；相容於 glab 的指令需由使用者自行測試。
- Windows 只有部分支援：單元測試在 CI 的 Windows 上執行，`topictree upgrade` 在 Windows 上盡力而為；終端機版面、`chat` 的 Ctrl-C、短指令的更新，以及採用你指定的除錯紀錄檔（`TOPICTREE_DEBUG=<檔案>`）的條件，還沒有在 Windows 機器上手動檢查過。
- 資料庫把 git hook 放在受版本控制的資料夾時（`core.hooksPath` 指向資料庫資料夾內，如 husky），`init` 不寫 hook 檔，而是印出 TopicTree 的 hook 呼叫行讓你手動加入。這些行會落在助手可依資料庫的 `Edit` 允許規則編輯的資料夾裡：請檢查那個資料夾的變更。
- hook 檔裡缺少 TopicTree 的 hook 呼叫行時，`topictree check` 會回報。呼叫行還在、卻已不會執行（上面有一行 `exit 0`，或外面包了條件）時，不會被發現。
- 針對資料庫 `.git` 的 deny 項目，曾在 macOS 的 Claude Code 裡試過另外兩種寫法：`.GIT/config` 和 commit 進去的 `.git` 連結，兩次編輯都被拒絕。其他寫法都沒有驗證過，Windows 的短檔名（8.3）也在內。
- 在 Claude Code 的各個設定檔裡，`status` 和 `init` 只看使用者的 `settings.json`（在 `CLAUDE_CONFIG_DIR` 裡，沒有設定時在 `~/.claude` 裡）。放在專案、本機或受管理的設定檔裡的權限項目看不到，所以只要使用者的檔案裡有至少一個 TopicTree 的項目，`status` 就會一直說缺少拒絕或詢問項目。`topictree setup claude` 也會把它們加進使用者的檔案，Claude Code 會把它的各個設定檔的清單合併起來。
- `status` 依文字完全相同來比對 Claude Code 的權限項目。寫成其他形式的項目，例如 Claude Code 較早的 `Bash(<command>:*)`，算是缺少；`topictree setup claude` 會在它旁邊加入 TopicTree 的寫法，`status` 說缺少拒絕或詢問項目的那行提示就會消失。只含這類寫法的檔案會被視為沒有任何 TopicTree 項目，所以在 `topictree setup claude` 執行過一次之前，`status` 不會提到缺少的項目。
- `status` 計算缺少的權限項目時，不含沒有存進設定檔的資料庫的項目。`PATH` 上找到的 `topictree` 不是正在執行的程式時（第二份副本、原始碼資料夾裡建出來的程式，或 `PATH` 上沒有），計數也不含依執行哪個程式而定的項目：程式檔、短指令的連結，以及短指令自己的項目。`init` 則計算所有缺少的項目，所以由這類副本執行時，它會一直把該副本自己的項目也算進去。
- 你刻意移除的 deny 或 ask 項目，每次 `status` 都會當成缺少而指出；`topictree setup claude` 會把項目放回去。
