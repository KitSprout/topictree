# 開發 TopicTree

[English](development.md) | **繁體中文**

說明程式 repo 的結構、建置、測試與發布，以及一項變更除了程式碼之外還要更新什麼。安裝與使用 `topictree` 請看 [README](../README.zh-TW.md)；如何提出變更、發 pull request 前的檢查和 push 前的隱私檢查，請看 [CONTRIBUTING.zh-TW.md](../CONTRIBUTING.zh-TW.md)。

## Repo 結構

- `go/`：Go 原始碼、拒收規則（`patterns.txt`，編譯進程式）、給助手的文字（`assistant/`，編譯進程式）、vendor 進來的模組（`vendor/`，屬於原始碼的一部分；約 10 MB，大多是 `golang.org/x/term` 所需的 `golang.org/x/sys`）、程式自己的內部套件（`internal/`：`atomicfile`、`calllog`、`filelock`、`gitrun`、`upgrade`、`userconf`）、單元測試和 `build.sh`。
  - `assistant/core/`：skill 的機制部分（`SKILL.md`、`folder.md`、`stops.md`）、描述的觸發句（`description.md` 第一行），以及每個資料庫共通的規則（`rules.md` 裡 `- ` 開頭的各行；`topictree settings` 會印出，`setup claude` 會列在 skill 本文裡）。
  - `assistant/templates/`：政策範本（`decisions.md`、`notes-tasks.md`、`topics.md`、`topic-pages.md`），各以 `when:` 那一行開頭；以及 `description.md`，skill 描述中的政策觸發句，用於沒有自己 `description.md` 的資料庫。資料庫可以把範本複製到自己的 `skills/` 資料夾（`topictree skill copy`）；`topictree setup claude` 會把核心、資料庫的政策檔和它自己的檔案組成要安裝的 skill。
- `tests/`：測試用的啟動程式（`bin/topictree`，執行 repo 的 `bin/` 裡這台機器用的執行檔）、案例測試（`cases.sh`，每個案例在 `cases/` 底下一個資料夾，共用的範例資料庫在 `stores/`，情境案例的輔助函式在 `scenario-lib.sh`，`after` 腳本的在 `after-lib.sh`，兩者共用的 `wait_for` 在 `wait-for.sh`；情境案例 `tt71-install-sh` 和 `tt72-site-build` 測試 `install.sh` 並建置產品頁）、案例測試主腳本的自我檢查（`cases-selftest.sh`）、某個情境案例和單元測試共用的拒收規則樣本，以及 skill 觸發評估（`skill-eval/`，手動執行，不在 CI 中）。
- `template/`：資料 repo 的起始檔案（母本）：`.gitattributes`、`README.md`（格式說明，以及如何手動讀寫資料庫）和它的翻譯 `README.zh-TW.md`，以及資料庫 README 的 Procedures 一節所連結的維護程序。資料 repo 會保留一份副本，讓它在沒有 TopicTree 時仍然看得懂；發布的版本若改了 `template/`，就到資料 repo 開一個 pull request 更新那份副本。資料庫的 `topictree.yaml` 由 `topictree init` 寫入。
- `.github/workflows/release.yml`：發布 Release 時，從它的標籤建置五個執行檔，把它們和 `SHA256SUMS` 附到 Release 上。
- `.github/workflows/pages.yml` 從 Release 標籤中的 `site/` 建置英文和繁體中文產品頁，並和同一標籤的 `install.sh` 一起發布到 GitHub Pages。
- `.github/release-notes-template.md`：每個 Release 的說明起始用的範本（見發布，Release 說明）。
- `.github/workflows/ci.yml`：以 `main` 或整合分支（`feat/<name>`）為目標分支的 pull request，以及推送到 `main` 時，在 Ubuntu 上執行單元測試、案例測試主腳本的自我檢查和分組的案例測試，另有一個 Windows job。
- `.github/pull_request_template.md`：新 pull request 的檢查清單。
- `install.sh`：從 Release，或從存有 Release 檔案的本機資料夾（`--from <folder>`），一條指令安裝 `topictree` 指令（見 README 的「安裝」）。由 Pages 提供；repo 的 Pages 來源設為「GitHub Actions」（Settings → Pages）。
- `site/` 包含靜態產品頁的英文和繁體中文內容、共用的範本、資產和字型、Python 建置腳本和它的測試（`test_build.py`）。見[產品頁的 README](../site/README.md)。
- `docs/`：給使用 TopicTree 的人看的使用指南（`guide.md`）、它的簡短做法（`how-to.md`）和本文件。
- `CONTRIBUTING.md`：如何提出變更。
- `SECURITY.md`：支援的版本，以及如何私下回報安全漏洞（只有英文版；GitHub 讀的是根目錄的檔案）。
- 翻譯：與根目錄 `README.md` 並列的 `README.zh-TW.md`、與 `CONTRIBUTING.md` 並列的 `CONTRIBUTING.zh-TW.md`、與 `guide.md` 並列的 `guide.zh-TW.md`、與 `how-to.md` 並列的 `how-to.zh-TW.md`、與 `template/README.md` 並列的 `template/README.zh-TW.md`，以及與本文件並列的 `development.zh-TW.md`。

## 分支

- `main`：已發布的版本線。合併進 `main` 並不會發布任何東西。
- 其他每項變更都放在自己的分支，開 pull request 合併進 `main`，由擁有者合併。較大的變更可以把數個 pull request 集中在一個整合分支（`feat/<name>`），完成並審查後一次合併進 `main`。
- pull request 合併後，它的分支會自動刪除。

## 變更要一併更新的地方

一個 pull request 包含它的程式碼、測試，以及下表中這項變更波及的所有地方；不留到之後再補。

| 變更涉及… | 也要更新 |
|---|---|
| 任何行為 | 一個案例（`tests/cases/<name>/`）或單元測試，變更前失敗、變更後通過 |
| 許多案例的輸出 | 在乾淨的工作目錄上用 `UPDATE=1` 更新它們的預期輸出（見測試），並檢查分組後的差異。 |
| 指令、選項或訊息 | 更新 `go/help.go` 中受影響的說明和案例輸出。skill 依賴的標記（`go/contract_test.go` 中的表格）要和它在表格中的那一列及 skill 檔案在同一個 commit 中修改。CLI 有變更時，在兩份使用指南、根目錄的兩份 README、`template/`、`go/assistant/`、兩份貢獻指南和 `.github/pull_request_template.md` 搜尋舊寫法。若 `TestHelpForms` 有檢查變更的寫法，也要更新。 |
| 原始碼檔案或程式介面 | 將新增的正式 Go 原始碼檔案（頂層或 `go/internal/` 下）登錄到 `go/surface_test.go` 的 `formatTwoFiles`。收錄的文字、匯入項目、設定鍵或預設值，或問題的屬性有變時，重新產生 `go/testdata/surface.txt` 並檢查差異。 |
| 問題代碼 | 更新 `go/problems.go` 及適用的測試，包括設定（`TestSettingsProblems`）、清單（`TestListProblems`）、頁面（`TestPageProblems`）或紀錄（`TestRecordProblems` 及適用時的 `TestRepairRouteSentences`）。代碼、措辭或阻擋寫入的行為有變時，更新介面清單。 |
| 拒收規則（`go/patterns.txt`） | 在 `tests/patterns-samples.txt` 加入應拒收和相近但應放行的範例（`TestPatternSamples`、`TestScanSpans` 和 `tests/cases/tt13-format-bump-gate-fixes` 的 S17 檢查）。重新命名標籤時，決定如何處理既有 `refuse.allow` 設定和決策的 `allow` 值，分別用舊值測試，並在 `template/README.md` 和 Release 說明記載任何遷移步驟。 |
| 使用者看到或要做的事 | 更新 `docs/guide.md` 和 `docs/guide.zh-TW.md`。安裝或初次使用有變時，也更新 `README.md` 和 `README.zh-TW.md`；某個操作範例的步驟有變時，也更新 `docs/how-to.md` 和 `docs/how-to.zh-TW.md`。 |
| 資料庫設定、預設值或檔案格式 | 更新 `template/README.md` 和 `template/README.zh-TW.md` 的資料庫參考說明。 |
| 警示或復原程序 | 視情況更新 `template/docs/procedures.md`，並檢查 `go/copy.go`、`go/assistant/core/` 和兩份使用指南中的相關指引。 |
| skill（`go/assistant/`） | 新增或重新命名隨程式提供的檔案時，更新適用的清單（`go/skills.go` 中的 `templates` 或 `addCore`）、安裝後的連結和測試資料。每個 core 和範本檔案都須小於 12,300 位元組（`TestSkillFileBudgets`），且每個政策範本都要保留 `when:` 那一行。確認組合後的 `description` 和 `when_to_use` 合計不超過 1,024 個字元（`<` 和 `>` 依 `&lt;`、`&gt;` 計算），並記下範本變更，供 Release 說明使用。描述的觸發句有變更時，執行 skill 觸發評估（見「測試」）。 |
| Claude 權限項目 | `topictree setup claude` 會補上缺少的項目並保留既有項目。新增時，請使用者執行該指令。移除或替換時，在 Release 說明中列出 `settings.json` 裡要清理的確切清單和項目，並在舊項目仍存在的情況下測試升級步驟。 |
| `template/` | 在 Release 說明中記載變更，並在發布後開 pull request 更新各資料 repo 的副本。 |
| `install.sh` | 更新 `tests/cases/tt71-install-sh` 的安裝檢查並以 `TSH=dash sh tests/cases.sh tt71-install-sh` 執行。視需要更新根目錄兩份 README 的安裝段落。 |
| 產品頁（`site/`）或程式輸出 | 修改產品頁時，同步更新 `site/content.json` 和 `site/content.zh-TW.json`。確認每句話仍符合程式的行為，再建置頁面並打開兩個語言的版本（見 `site/README.md`）。 |
| repo 的建置、測試或發布方式 | 更新 `docs/development.md` 和 `docs/development.zh-TW.md`。檢查項目有變時，也更新 `CONTRIBUTING.md` 和 `CONTRIBUTING.zh-TW.md`。 |
| Go 建置映像檔或最低 Go 版本 | 更換映像檔時，更新「建置」一節與 `.github/workflows/release.yml` 的映像檔標籤。提高最低版本時，更新 `go/go.mod` 的 `go` 指示，並確認建置映像檔符合要求。 |
| Go 相依套件 | 變更相依套件需求後，執行 `(cd go && go mod tidy && go mod vendor)`，並讓 `go/go.mod`、`go/go.sum` 與 `go/vendor/` 保持同步，供使用 vendor 的建置使用。 |
| 發布的目標平台或資產名稱 | 視需要更新 `go/build.sh`、`install.sh`、`tests/bin/topictree`、案例測試主腳本來源檢查（`tests/cases.sh`）中的執行檔數量、`tests/cases/tt71-install-sh` 中的安裝檢查、`.github/workflows/release.yml`，以及根目錄兩份 README 的資產表。 |

`go/main.go` 的版本號只在發布用的 pull request 裡改（見發布）。

## 建置

測試執行 git 忽略的 `bin/` 資料夾中的執行檔。案例測試主腳本會比對 `topictree version --source` 和 `go/build.sh --sum`，不一致時記為測試失敗並繼續執行；它也會檢查五個 `bin/topictree-*` 執行檔是否都帶有這個校驗和。校驗和依路徑順序計算，納入各檔案相對於 `go/` 的路徑及內容，包括 `go/go.mod`、`go/go.sum`、`go/patterns.txt`、頂層非測試的 `go/*.go`、`go/internal/` 下非測試的 `.go` 檔，以及 `go/assistant/` 和 `go/vendor/` 下的每個一般檔案。這些輸入有變時要重新建置，建置方式（`go/build.sh`）或工具鏈有變時也要重新建置，因為校驗和未涵蓋後兩者。已安裝 Go 時，在 repo 根目錄建置所有目標。

```
sh go/build.sh bin
```

要用官方 Go 映像檔建置，請以唯讀方式掛載原始碼，並在本機寫出執行檔。

```
docker run --rm -v "$PWD/go":/src:ro golang:1.27.5 sh /src/build.sh --tar > /tmp/topictree-bin.tar
mkdir -p bin && tar -xf /tmp/topictree-bin.tar -C bin
```

release workflow 使用這個映像檔從標籤建置。要重現相同的執行檔，請使用相同的原始碼、Go 工具鏈、建置環境和旗標，包括 `GOFLAGS` 等從環境沿用的設定。

## 測試

CI 使用 Go 1.27.5。在 `go/` 裡，第一個 job 先下載模組、執行 `go mod verify`，再把模組重新 vendor 到暫存資料夾（`go mod vendor -o`），與 `go/vendor/` 比對（`diff -r`），所以手動改過或已經過時的 `go/vendor/` 會讓 CI 失敗；接著執行 `go vet ./...` 和 `go test -race -timeout 30m ./...`。要自己執行這項檢查：`cd go && go mod download && go mod verify && go mod vendor -o /tmp/vendor-check && diff -r vendor /tmp/vendor-check`（需要網路）。另一個 job 同時加上 `-tags upgradetest` 再執行一次，這個標籤會編入升級測試用的掛鉤（假的 release 主機、要替換的另一個程式檔、會失敗的替換）以及端對端升級測試；release 的建置從不使用它。這第二個 job 還會從 0.13.0 的標籤建置一份程式，對它執行回退測試（`TT_TEST_013_BINARY`），並測試從最新的 Release 與 0.14.0（各從它的標籤建置）以及標成 0.98.0 的這份原始碼升級，再回退，相同的只測一次（`TT_TEST_PREV_BINARY`）。Windows 和 macOS job 加上標籤時只跑升級測試（`-run 'Upgrade|E2E|Swap|Stage|Finish|Rollback|Downgrade|UnderTag|RefreshBinaryAt'`），不把整套測試跑兩次。Shell 測試會先建置執行檔，再用 Ubuntu 的 `/bin/sh` 執行；案例測試主腳本的自我檢查（`tests/cases-selftest.sh`）由一個獨立的小 job 執行。CI 依 C locale 排序案例名稱，將從零開始的索引除以八，按餘數分組；各組以 `SCENARIO_NO_SKIP=1` 執行，因此情境案例中跳過的檢查在那裡會失敗。分組測試失敗時，CI 會上傳該組的執行資料夾，內含日誌和失敗的案例。CI 和 macOS workflow 的每個 job 都設有時限（`timeout-minutes`）：執行 `go test` 的 job 時限長於 `go test` 本身 30 分鐘的 `-timeout`，讓卡住的測試由 Go 自己回報；其他 job 約為它最近通過的執行中最長一次的三倍，至少 10 分鐘，卡住的 job 會在時限到時停止。Windows job 執行 `go vet ./...` 和 `go test -count=1 -timeout 30m ./...`，所有單元測試都會在 Windows 上執行；檢查 POSIX 專屬行為（權限位元、POSIX 的 `build.sh`、Git for Windows 不接受的名稱）的測試會附上原因跳過，執行環境無法建立符號連結時，用到符號連結的測試也會跳過。Shell 測試只在 Unix 上執行。CI 不涵蓋在 Windows 上執行 `chat` 時按 Ctrl-C 的情況。

macOS workflow（`macos.yml`）在推送到 `main` 時和手動觸發時（Actions → macOS → Run workflow）執行，pull request 不會觸發：一個 job 跑單元測試和案例測試主腳本的自我檢查，案例分四組（同樣的規則，除以四取餘數），因為在 macOS 上測試要久得多（見下文）。發布前確認它在 `main` 上最近一次執行通過；若那次失敗或被取消，就手動執行一次。govulncheck workflow 在 pull request、推送到 `main`、每週一和手動觸發時，用 Go 漏洞資料庫檢查 Go 模組，以及 CI 所用 Go 版本的標準函式庫。

- 在 `go/` 執行 `go vet ./...` 和 `go test -race ./...`。修改 `upgrade` 或它的套件後，兩者都再加上 `-tags upgradetest` 執行一次。`TT_TEST_013_BINARY=<0.13.x 的程式> go test -tags upgradetest -run Real013 .` 還會回退到真正的 0.13 release（用該標籤的 `go/build.sh` 建置一份）；沒有這個變數時，該測試會跳過。`TT_TEST_PREV_BINARY=<較早的程式> go test -tags upgradetest -run RealPrev .` 會從該程式升級到標成 0.99.0 的這份原始碼的建置，再回退；測試從程式的 `version` 那一行讀出版本，不是 `<n>.<n>.<n>` 的形式或不比 0.99.0 舊時失敗。該程式須以 `upgradetest` 標籤建置（已發行的執行檔沒有測試掛鉤，無法使用），請在某個標籤的檢出中，於其 `go/` 資料夾執行 `CGO_ENABLED=0 go build -mod=vendor -buildvcs=false -trimpath -tags upgradetest -ldflags "-X main.srcsum=$(sh build.sh --sum)" -o <程式> .` 建置，與 CI 的第二個 job 相同；或用這份原始碼，在 `-ldflags` 加上 `-X main.version=0.98.0`，把它標成較舊的版本；沒有這個變數時，這些測試會跳過。比對快速路徑與整個資料庫結果的測試會抽樣測試資料庫、變體和隨機步驟。`TT_FULL_TESTS=1 go test -timeout 60m .` 會跑全部的資料庫、變體和步驟，需要好幾分鐘。
- `TestHelpComplete` 檢查說明表是否有指令條目，以及有限的原始碼掃描找到的選項在說明中是否附有解釋。部分選項有例外。`TestDocsNameKnownCommands` 檢查行內程式碼及程式碼區塊中 `topictree` 後的第一個指令詞，也會在一般文字中查找特定的停用寫法。它會掃描根目錄的 README，以及 `docs/`、`template/`、`template/docs/`、`go/assistant/core/` 和 `go/assistant/templates/` 裡的 Markdown 檔案。請自行檢查子指令和選項，包括兩份貢獻指南及 PR 範本中的範例。
- `go/testdata/surface.txt` 收錄說明、設定鍵與預設值、問題的屬性、`formatTwoFiles` 中的字串常值和匯入項目，以及較早期檔案中的部分字串，限於 `case` 或相等、不等比較式中的字串。用 `(cd go && TT_UPDATE_SURFACE=1 go test -run TestSurface .)` 從根目錄重新產生，並檢查差異。
- 終端機上的文字：renderer 向 `go/term.go` 取得它所寫入的輸出串流的版面，版面在每個行程中於 `run()` 開頭讀取一次。在終端機上，版面包含終端機的寬度（讀不到時為 80），用來截斷與換行，並在 `NO_COLOR` 為空值或未設定（設為非空的值時不用粗體）、`TERM` 不是 `dumb`，以及在 Windows 上成功開啟主控台的跳脫序列時，以粗體顯示標題。不在終端機上時（檔案、管線、緩衝區）版面是純文字的，輸出正是純文字，也就是案例、golden 檔和助理看到的內容。只有終端機才會呈現的部分（截斷、換行、粗體）由 `go/term_test.go` 中的 `TestTerm` 測試在 Go 中檢查，這些測試直接把套件變數 `streams` 設成終端機的版面；沒有測試在虛擬終端機上執行，所以實際終端機和 Windows 主控台上的接線要以手動檢查。
- `TestNowGoldenSweep`、`TestNowGoldenGaps` 與 `TestNowNestedEqualsBefore` 會逐位元組比對 `go/testdata/now-golden/` 下 `now` 的 golden 檔。文字 golden 檔把 `say` 的輸出記在 `#### say` 區段，並在標準輸出中每一行 `say` 原本出現的位置留下 `(say)` 標記。只在有意改變時，於乾淨的工作目錄上從 `go/` 執行 `TT_UPDATE_NOW_GOLDEN=1 go test -run 'TestNowGolden|TestNowNestedEqualsBefore' .` 重寫 golden 檔（設定了 `CI` 時會被拒絕），並檢查差異。
- 用 `sh tests/cases.sh [-j <n>] [<case>…]` 執行案例；沒有指定名稱時執行全部案例，找不到任何案例的執行會失敗。範例資料庫、指令和預期輸出詳見 `tests/cases.sh` 開頭。`TSH="bash --posix"` 或 `TSH=dash` 會更換執行啟動程式與安裝腳本的 shell。測試主腳本或案例輔助腳本有變更時，直接用另一種 shell 執行，因為案例測試主腳本以 `sh` 執行輔助腳本與平行執行程式。案例的 `after` 腳本必須以 0 結束：失敗的 `after` 腳本會讓案例失敗。
- 情境案例（格式見 `tests/cases.sh` 開頭）以 shell 腳本 `scenario` 取代 `cmd`，用於單一指令無法呈現的情況：在它自己建立的資料庫上執行數個指令，每個檢查之後接 `ok "<id> <words>"` 或 `no "<id> <words>"`。主腳本用 `sh` 在它自己的執行資料夾（`W`）中執行它，由 `tests/scenario-lib.sh` 在那裡提供它自己的 HOME、git 身分和設定、輔助函式（`t`、`tw`、`show`、`has`、`confirm`、`g`、`scenario_seed`、`must` 等），以及只收 `PASS <id>`、`FAIL <id>` 或 `SKIP <id>` 的紀錄，`<id>` 是標籤的第一個字；它印出的其他內容都寫進執行資料夾裡的 `side.log`。`scenario.out` 依序列出預期的 `PASS <id>` 行：紀錄必須與它相同，腳本也必須以 0 結束。主腳本要等腳本在它自己的 shell 中用 `&` 啟動的背景工作都結束後才讀紀錄，腳本提早停止時（`must`、`exit`、`set -u` 的錯誤）也一樣，所以背景工作晚印出的檢查也會比對；它不等背景工作再分離出去的子程序（`( cmd & )`），也不等在 `$( )` 裡啟動的工作。情境案例不得留下永不結束的背景工作，否則執行會卡住（在 CI 上卡到 job 的時限為止），也不得自己設定 `EXIT` trap，那會取代主腳本的等待。`skip <id>` 用於在這台機器上無法執行的檢查（缺少某個工具），只有該 id 列在案例的 `skips` 檔中、且不在 `SCENARIO_NO_SKIP=1` 下時才算通過。失敗時會指出第一個不同的行、失敗、沒有執行或不在預期中的 id、從第一個失敗檢查之前最後一個通過的檢查起的 side log，以及保留下來的執行資料夾：在那裡讀 side log 的 `[<copy> rc=<n>]` 行。情境案例不得在執行資料夾以外寫入任何東西：改動了主腳本自己的 HOME、設定或 Claude Code 資料夾的情境案例會失敗。由於紀錄只含 id，檢查措辭仍用腳本裡的 `has` 檢查。有語法錯誤的情境案例會在執行前就以語法錯誤失敗；`tt<NN>-…` 案例保存原本腳本測試的檢查，而情境案例的名稱不得含有它的 `has` 檢查要找的字（執行資料夾底下的路徑就會讓該檢查通過；`tests/cases-selftest.sh` 遇到這種名稱會失敗）。
- `UPDATE=1 sh tests/cases.sh [-j <n>] [<case>…]` 更新案例的預期輸出（沒有指定名稱時是全部案例）：對 `stdout`、`stderr` 或 `after.out` 不符的每個案例，把正規化後的實際輸出寫進案例資料夾，再跑一次該案例，通過時印出 `BLESSED <case>: <files>`。第二次執行仍不符時（真實日期、未正規化的 id、會變動的順序），它會把檔案放回原狀，該案例失敗。它絕不寫入不符的 `code`、`after` 腳本失敗的案例的輸出、仍含有真實路徑（執行資料夾、repository、`HOME` 或 `TMPDIR`）的輸出，執行檔過期時也什麼都不寫；只有每處不符都已更新時，才以 0 結束。對情境案例，它把紀錄寫進 `scenario.out`，`SKIP <id>` 寫成 `PASS <id>`，只新增 id、絕不刪除：預期的 id 沒有執行、紀錄含有 `FAIL` 行或不允許的跳過、腳本以非 0 結束，或它在執行資料夾以外寫入時，它什麼都不寫。只有 `UPDATE=1` 會更新；其他值都是一般執行。只更新這次修改本來就要改變的輸出，絕不更新還沒弄清楚原因的失敗，而且要在乾淨的工作目錄上執行，讓 `git diff` 只顯示它寫入的內容；中途被停止的更新可能留下已寫入、卻還沒經過第二次執行的檔案，`git checkout tests/cases` 可以把它們放回原狀。檢查方式：先看 `git diff --stat tests/cases`，再用 `git diff -U0 tests/cases | grep '^[-+][^-+]' | sort | uniq -c | sort -rn` 把相同的變更行分組，同一處措辭變更在許多案例中只算一行，例外的變更就會顯露出來；逐一閱讀這些例外。最後交給 CI 確認。
- `go/contract_test.go` 守護 skill（`go/assistant/`）要助理依賴的內容。它的表格列出每個標記或結束代碼：一個 id、一個正規表示式、輸出串流（`stdout`、`stderr` 或 `after.out`）、允許的結束代碼，以及做出這項承諾的 skill 檔案和其中的字句。案例資料夾的 `contract` 檔列出該案例預期輸出所固定的標記 id，一行一個（空行和以 `#` 開頭的行不計）。加了標記的案例，其預期串流沒有符合所列標記的行、`code` 不是該標記允許的代碼、`contract` 檔列出未知的 id，或某個標記沒有任何案例固定時，`TestSkillContract` 會失敗。表格某列的字句已不在它的 skill 檔案中時，`TestSkillPromises` 會失敗；它也檢查第二張表，列出案例無法固定的承諾（輸出含有 commit 的雜湊值，或只有 `upgradetest` 建置才會產生），以及固定每項承諾的 Go 測試。`TestRunExitCodes` 檢查 run 的結束代碼 0、1 和 3，以及 `rules` 把拒絕訊息印在標準輸出並以 0 結束。因此，更新預期輸出時若改了某個標記的措辭，契約測試就會失敗：標記的措辭、它在表格中的那一列、相關案例和 skill 檔案要在同一個 commit 中一起修改。
- `sh tests/cases-selftest.sh` 在暫存資料夾中建立幾個小案例（`CASES_DIR`），檢查案例測試主腳本本身（更新模式和它的拒絕條件、情境案例的形式和隔離、來源檢查、找不到任何案例的執行，以及主腳本的測試專用變數：它們只在自我檢查自己的標記存在時才算數，`-j` 的執行程式則要有上層主腳本寫下的檔案）。修改 `tests/cases.sh` 或 `tests/scenario-lib.sh` 後執行它，也要在 `TSH=dash` 和 `TSH="bash --posix"` 下執行，這兩者會同時更換執行主腳本和啟動程式的 shell。
- `sh tests/matrix.sh [-j <n>] [-o <log folder>] [<entry>…]` 在 docker 中跑完整的測試矩陣，任何裝有 docker 的機器都能執行：單元測試（`unit`：`go vet`，含 Windows，以及 `go test -race`），以及搭配 dash、bash、`bash --posix` 和 busybox sh（`dash`、`bash`、`bash-posix`、`busybox`；bash 這兩項由 `TSH` 用 bash 執行啟動程式和安裝腳本，測試主腳本仍用 dash）的案例測試與案例測試主腳本的自我檢查，每一項以檔案擁有者的身分在各自的容器中同時執行。它測試的是工作目錄在提交時的內容（已追蹤檔案的目前內容，以及未被忽略的未追蹤檔案）；選擇 shell 測試時，會在 CI 所用版本的 Go 映像中建置執行檔（可用 `GO_IMAGE` 指定其他映像），選擇 `busybox` 時則用 `tests/busybox.Dockerfile` 建置 busybox 映像，並把各測試的紀錄、`summary.txt` 和失敗的 shell 測試的執行資料夾（`<entry>-<cases|selftest>-run.tar`；自我檢查則是它的暫存資料夾）寫到 `bin/matrix/<time>-<process id>/`（或 `-o` 指定的資料夾）。`-j` 設定每種 shell 的案例執行程式數（預設為 docker 可用的 CPU 數平均分給各 shell）。在同時有其他工作在跑的 10 核心機器上，把矩陣分成兩半執行（先 `unit dash bash`，再 `bash-posix busybox`），分別花了約 25 分鐘和 30 分鐘，幾乎都花在案例測試上。
- 在 macOS 上，測試比在 Linux 上慢好幾倍。每個案例建立的資料庫都有自己的一份執行檔，而 macOS 會在每個新執行檔第一次執行時逐一檢查（在 Apple M4 上每個約 0.7 秒），所以增加案例執行程式數幫助不大。當 `PATH` 上找到的 git 是 `/usr/bin/git`（每次呼叫都會查找開發者工具的 shim）時，測試會把選定的開發者工具資料夾放在 `PATH` 中 `/usr/bin` 之前（`tests/fast-git.sh`），讓案例測試快約四分之一。
- checkout 案例使用本機的 Git 遠端測試 `core.autocrlf=true`。Git 狀態乾淨的 checkout 案例會執行印出的[修復指令](../template/docs/procedures.md#repairing-a-checkout-with-crlf-line-endings)，確認工作檔案使用 LF、Git 狀態乾淨，且 `topictree check` 不再回報問題。Windows 交叉建置驗證編譯。要驗證 Windows 上的 checkout 行為，需使用 Git for Windows 執行案例。
- `sh tests/skill-eval/run.sh <binary> [runs]` 用指定的 TopicTree 執行檔設定 skill，檢查新開的 Claude Code 對話是否會為應使用 skill 的請求載入組合後的 skill，並對相近但無關的請求不載入（見[它的 README](../tests/skill-eval/README.md)，英文）。它需要已登入的 `claude` 和 `jq`，且會消耗模型用量，所以不在 CI 中；在 skill 描述變更後和發布前執行。
- 調查某次呼叫做了什麼時（時間花在哪裡、哪一次 git 執行失敗、它為什麼這樣結束），用 `TOPICTREE_DEBUG=1` 執行它一次，或用 `TOPICTREE_DEBUG=<絕對檔案路徑>` 把它的內容另外存放，再讀那個檔案：它的 `start`、`env`、`git`、`phase` 和 `end` 行，以及它啟動的 hook、batch 寫入和巢狀呼叫以各自 pid 寫下的行（[使用指南](guide.zh-TW.md#使用紀錄與除錯紀錄)）。在測試裡，測試自己的機器（`newUsageMachine`）把測試執行檔當成 topictree 執行，所以一次呼叫和它啟動的每個子執行都寫到測試讀取的那個檔案。這個檔案含有路徑、頁面名稱、訊息和變數的值：絕不要原封不動附在 issue 或 pull request 裡。
- 發布前，擁有者會執行 `sh tests/matrix.sh`：在 Linux 上用 bash、`bash --posix`、dash 和 busybox sh 跑單元測試、案例測試和案例測試主腳本的自我檢查。

## 發布

1. 在發布用的分支中更新 `go/main.go` 的版本號，並用 `grep -rFn '<old version>' tests/cases` 搜尋測試資料。更新使用當前執行檔版本號的預期結果，包括範本標記和 rebase 輸出，並保留測試資料中的歷史版本號。重新產生並檢查 `go/testdata/surface.txt`、重新建置和執行測試，再由擁有者將 pull request 合併進 `main`。

   在發布用的 pull request 中，更新英文和繁體中文產品頁的文字，以反映這次 Release 的新增或變更，且只描述該 Release 實際提供的內容。
2. 打標籤之前，確認 `main` 上合併後的 commit 其 CI、govulncheck workflow 和 macOS workflow 都是綠的，且該處的 `go/main.go` 就是這個版本號。接著由擁有者從 `main` 發布 GitHub Release，標籤是 `v` 加上該版本號，並標為 pre-release。Release 說明依下方的[Release 說明](#release-說明)撰寫，其中也規定了要告訴使用者的權限項目、skill 和 `template/` 變更。設定時會以已知且已儲存的基底為準回報範本變更，複製過的政策會繼續生效，直到資料庫擁有者檢查並編輯它。
3. 發布 Release（pre-release 也一樣）會啟動兩個 workflow。release workflow 會檢查標籤、建置五個執行檔、檢查各自內含的原始碼校驗和，並檢查 Linux 執行檔回報的是標籤的版本號。這個階段若失敗，會在上傳前停止。`gh release upload --clobber` 會先刪除要替換的資產，且沒有回復機制，因此上傳失敗可能造成資產缺漏或不一致。驗證（第 5 步）發現上傳失敗後資產缺漏或與 `SHA256SUMS` 不符時，擁有者對同一個標籤重跑 release workflow 以替換整組資產，再重新下載並驗證。標籤與 `go/main.go` 的版本號不符，或建置失敗，重跑不能解決：標籤不能移動，所以要修正原因並發布新版本。
4. Pages workflow 簽出 Release 標籤，並以 Python 3 建置其中的 `site/`。英文版發布到 `index.html`，繁體中文版發布到 `zh-TW/index.html`，兩頁共用資產。標籤中的 `install.sh` 發布到 `https://kitsprout.github.io/topictree/install.sh`，所以在 Release 還是 pre-release 時，新的產品頁和安裝程式就已上線。手動執行時，這個 workflow 建置的是 repo 的最新 Release；新的 Release 還是 pre-release 時，那仍是前一個 Release，會把它的產品頁和安裝程式放回去。若發布時的那次 Pages 執行失敗，請重跑那次失敗的執行（它建置的是當初啟動它的標籤），不要手動啟動 workflow。從 Release 資產安裝執行檔後，`install.sh` 會嘗試用 `topictree setup claude --skills` 只更新 skill，需要一個資料庫和已存在的 Claude Code 設定資料夾。更新失敗時，安裝腳本會回報、保留執行檔，並以成功狀態結束。設定過程可能保留受保護的 skill，包括來自較新版本的 skill。若更新失敗，請解決回報的問題後重試 `topictree setup claude --skills`。以其他方式升級後，用 `topictree status` 檢查 skill 是否有差異，再執行同一個指令更新 skill。
5. Release 還是 pre-release 時，安裝程式的預設（`releases/latest/download`）和 `topictree upgrade`（讀 `releases/latest` 的轉址）仍然提供前一個 Release，因為兩者讀的都是 repo 的最新 Release，而 GitHub 不會讓它指向 pre-release。擁有者要檢查這一點（`https://github.com/KitSprout/topictree/releases/latest` 仍是前一個 Release），再檢查新的 Release：
   - 兩個 workflow 都成功；
   - 資產：下載到空資料夾，五個預期的執行檔齊全且都列在 `SHA256SUMS` 中，在該處 `sha256sum -c SHA256SUMS` 通過，且其中一個執行檔的 `version` 回報新版本號；
   - 在乾淨的容器中，用 Pages 上的安裝程式加 `--version v<new>` 安裝它；
   - 在容器中，從標成較舊版本的建置執行 `topictree upgrade --version <new>`：用標籤的原始碼，`cd go && go build -mod=vendor -ldflags "-X main.version=<older>" -o <file> .`（`go/main.go` 的 `version` 是連結器可以設定的字串變數；`build.sh` 不會設它，而較舊的 Release 可能沒有 `upgrade` 可以當起點）。
6. 接著由擁有者編輯該 Release，取消 pre-release 標記並標為最新（這不會再次啟動任何 workflow），然後檢查：從標成較舊版本的建置執行 `topictree upgrade --check`，以及不加 `--version` 的安裝程式，現在都提供這個版本；兩種語言的產品頁都能載入且連結可用；README 和 repo 的 About 都連到產品頁。

### Release 說明

Release 的說明就是它在 GitHub 上的內文，用英文撰寫。每個 Release 都從 `.github/release-notes-template.md` 開始：各節依範本的順序，空的節省略，除非範本標明它一律要有。

**版本號。** 1.0.0 之前，若 Release 在「Breaking changes」或「Removed」下有任何項目，就提高中間的數字（0.14.0 到 0.15.0）；其他 Release 提高最後的數字（0.14.0 到 0.14.1）。只提高最後數字的 Release 沒有「Breaking changes」或「Removed」節。

**Breaking changes。** 以前能用的東西停止運作或改變做法，而使用者不採取行動就無法恢復，就是 breaking。對腳本來說，只有它讀取下列內容時才算：
- `--json` 文件：移除、改名或改變意義的鍵，或新的 `version`（新增鍵不算 breaking）；
- 結束碼；
- 指南稱為固定的字句，以及 skill 所依賴的標記（`go/contract_test.go`）；
- 使用者自訂指令再也不能使用的指令名稱、選項或字詞；
- 使用者自己寫的檔案格式：設定檔、資料庫的檔案、`commands.yaml`、`chat.yaml`。

以前接受、現在拒絕的輸入算 breaking。升級後使用者必須做的事也算：執行 `topictree setup claude`、移除權限項目、重新確認指令、修正 `check` 現在會回報的頁面。文字輸出的其他變更不算 breaking：放在「Changed」，腳本應讀 `--json`。

**項目。** 一個項目是一條現在式的 bullet，用使用者的詞彙。開頭是放在反引號裡的指令、選項或領域，結尾是發布它的 pull request，寫成 `(#20)`（有的話）。「Added」和「Changed」的項目最多三行，並連結 Release 標籤上 `docs/guide.md`（對貢獻者則是本文件）的相關章節；指南還沒描述的變更是文件的缺口，發布前補上。「Breaking changes」、「Removed」、「Fixed」和「Security」的項目可以到約五行，因為指南只描述目前的狀態：它要說明以前是什麼、現在是什麼、該怎麼做。更長的遷移步驟放進「Upgrading」下的編號步驟，項目指向那些步驟。

**一項變更，一個項目。** 新功能的項目放在「Added」；它造成破壞的每個後果各自是「Breaking changes」下的一個項目，並指名該功能。同一句話不在兩節重複。「Highlights」和「Upgrading」不是項目節：它們指向項目，不重述。

**Upgrading。** 一律要有。`### Before` 排第一，指名哪些 Release 的升級步驟也適用於從更舊版本升級的人，並以「Upgrade every machine that writes to the store.」結尾。`### Claude Code and templates` 一律要有，且每次都要說明：
- 新增了哪些權限項目，以及 `topictree setup claude` 會加入它們；移除或替換了哪些，並指名要清理的 `settings.json` 清單和項目；或沒有變更；
- skill 有沒有變更，以及對有複製範本的資料庫，用 `topictree skill diff <template>` 檢查它們；
- `template/` 有沒有變更、變了什麼，以及要把它複製到每個資料 repo。

給腳本的步驟以連結列出與腳本有關的 Breaking 項目。`### Going back` 說明如何回到前一個版本，以及 `topictree upgrade --version` 能回到的最舊版本。

**內容。** 只描述這個 Release 提供的內容，照它提供的樣子描述：在同一個週期內做了又再改的變更只描述一次。不提內部的東西：不寫計畫名稱、步驟名稱或審查名稱。已知限制說明這個 Release 不做什麼，不提計畫。平台說明直接說明哪些沒有驗證。「Security」涵蓋所保護的東西的變更，不論方向。連到本 repo 檔案的連結用 Release 的標籤（`blob/vX.Y.Z/`），不用 `main`。

**檢查。** 發布前，由沒有撰寫說明的人對照 Release 的 commit 上的程式檢查說明；說明提到的每個指令、選項、輸出和步驟都必須在那裡成立。

**發布之後。** 從 Release 標為最新的那一刻起，內文不重寫（還是 pre-release 時，內文仍可更正）。若某個 Release 不該使用，或日後發現問題，就在最上方加一則通知：以日期開頭的引用區塊，說明該改用什麼。

## 慣例

- **翻譯。** 根目錄的 `README.md`、`CONTRIBUTING.md`、`docs/guide.md`、`docs/how-to.md`、`template/README.md` 和本文件，旁邊各有一份繁體中文翻譯（`.zh-TW.md`）；兩者不一致時以英文版為準。修改任一份時，在同一個 pull request 裡同步修改另一份。
- **公開文件**只描述目前的狀態，不寫歷史或計畫；README 不寫版本號。「TopicTree」是產品名，`topictree` 是指令。
- **每次 push 前：** 做 [CONTRIBUTING.zh-TW.md](../CONTRIBUTING.zh-TW.md#隱私與安全) 裡的隱私檢查。拒收規則守護的是資料庫的資料，不是這個 repo。
