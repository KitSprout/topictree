# 開發 TopicTree

[English](development.md) | **繁體中文**

說明程式 repo 的結構、建置、測試與發布。安裝與使用 `topictree` 請看 [README](../README.zh-TW.md)。

## Repo 結構

- `go/`：Go 原始碼、拒收規則（`patterns.txt`，編譯進程式）、給助手的文字（`assistant/`，編譯進程式：每個資料庫共通的規則 `rules.md`，以及 `topictree setup claude` 寫入的 Claude Code skill：`SKILL.md` 和它的參考檔）、vendor 進來的模組（`vendor/`，屬於原始碼的一部分）、單元測試和 `build.sh`。
- `tests/`：測試用的啟動程式（`bin/topictree`，執行 repo 的 `bin/` 裡這台機器用的執行檔）、腳本測試（`test.sh`）、案例測試（`cases.sh`，每個案例在 `cases/` 底下一個資料夾，共用的範例資料庫在 `stores/`），以及腳本測試和單元測試共用的拒收規則樣本。
- `template/`：資料 repo 的起始檔案（母本）：`.gitattributes`、`README.md`（格式說明，以及如何手動讀寫資料庫）和資料庫 README 的 Procedures 一節所連結的維護程序。資料 repo 會保留一份副本，讓它在沒有 TopicTree 時仍然看得懂；發布的版本若改了 `template/`，就到資料 repo 開一個 pull request 更新那份副本。資料庫的 `topictree.yaml` 由 `topictree init` 寫入。
- `.github/workflows/release.yml`：發布 Release 時，從它的標籤建置五個執行檔，把它們和 `SHA256SUMS` 附到 Release 上。
- `.github/workflows/pages.yml`：發布 Release 時，把它的 `install.sh` 放上 GitHub Pages，網址是 `https://kitsprout.github.io/topictree/install.sh`。
- `install.sh`：從 Release 一條指令安裝 `topictree` 指令（見 README 的「安裝」）。由 Pages 提供；repo 的 Pages 來源設為「GitHub Actions」（Settings → Pages）。
- `docs/`：給使用 TopicTree 的人看的使用指南（`guide.md` 和 `guide.zh-TW.md`）和本文件。
- 與根目錄 `README.md` 並列的 `README.zh-TW.md`、與 `guide.md` 並列的 `guide.zh-TW.md`，以及與本文件並列的 `development.zh-TW.md`：它們的繁體中文翻譯。

## 分支

- `main`：已發布的版本線。合併進 `main` 並不會發布任何東西。
- 其他每項變更都放在自己的分支，開 pull request 合併進 `main`，由擁有者合併。較大的變更可以把數個 pull request 集中在一個整合分支（`feat/<名稱>`），完成並審查後一次合併進 `main`。
- pull request 合併後，它的分支會自動刪除。

## 建置

執行檔不 commit。測試執行的是 repo 的 `bin/` 資料夾（git 忽略）裡的執行檔，它們必須與 `go/` 的原始碼一致；兩套測試都會先檢查這一點（比對 `topictree version --source` 和 `go/build.sh --sum`）。只要改了 `go/` 的原始碼（`_test.go` 檔和 `testdata/` 除外，校驗和不包含它們），就要建置全部執行檔。已安裝 Go 時：

```
sh go/build.sh bin
```

或使用官方 Go 映像檔，原始碼以唯讀方式掛載，執行檔由主機寫入：

```
docker run --rm -v "$PWD/go":/src:ro golang:1.27.3 sh /src/build.sh --tar > /tmp/topictree-bin.tar
mkdir -p bin && tar -xf /tmp/topictree-bin.tar -C bin
```

release workflow 也在同一個映像檔裡，用同樣的方式從標籤建置 Release 的執行檔；相同的原始碼和 Go 版本會產生相同的位元組，所以除非這次變更就是要升級 Go，否則請用這個版本（即上面的映像檔標籤）；要升級時，`.github/workflows/release.yml` 也要一起改。

## 測試

- 在 `go/` 裡：`go vet ./...` 和 `go test -race ./...`。單元測試中，`TestHelpComplete` 要求 help 涵蓋程式解析的每個指令和選項，`TestDocsNameKnownCommands` 要求文件（README、`docs/`、skill、`template/`）只寫存在的指令。
- 介面清單 `go/testdata/surface.txt` 列出程式的每個指令、選項、鍵和訊息，讓新增的名稱會出現在 diff 裡；變更後用 `TT_UPDATE_SURFACE=1 go test -run TestSurface .` 重新產生。
- 腳本測試 `sh tests/test.sh` 和案例測試 `sh tests/cases.sh [<案例>…]`：一個範例資料庫、一個指令，以及它必須產生的輸出，詳見 `tests/cases.sh` 開頭的說明。兩者也能透過 `TSH` 在其他 POSIX shell 下執行，例如 `TSH="bash --posix"` 或 `TSH=dash`。


## 發布

1. 在分支上把新版本號寫進 `go/main.go`，以及會印出版本的案例的預期輸出（`grep -rl 'topictree <舊版本>' tests/cases`），重新建置執行檔並跑測試；合併進 `main` 的 pull request 由擁有者合併。
2. 擁有者從 `main` 發布一個 GitHub Release，標籤是 `v` 加上 `go/main.go` 裡的版本號，例如 `v1.2.3`。
3. release workflow 檢查標籤與 `go/main.go` 是否一致，從標籤建置五個執行檔，確認每個都帶有標籤原始碼的校驗和，再把它們和 `SHA256SUMS` 附到 Release 上。標籤不一致、建置或檢查失敗，或上傳失敗時，workflow 會失敗，什麼都不附。
4. `topictree` 指令從 Release 附的檔案安裝（見 README 的「安裝」）；pages workflow 把標籤上的 `install.sh` 放上 GitHub Pages。用 `topictree setup claude` 設定過的機器，第一次以較新版本執行會用到資料庫資料夾的指令，或針對任務或資料庫自己的種類執行會讀取資料庫的 `help add <kind>` 時，就會拿到新的 skill（`version`、`help`、`help <command>`、`help add note`、`help add decision`、`scan` 和 `identity` 不算）；只有 `go/main.go` 的版本比寫入 skill 的版本高時才會重寫，所以每個改到 skill 的 Release 都要提高版本號。新增權限項目的 Release 要在說明裡寫明：由 `setup claude` 加入。

## 慣例

- **翻譯。** 根目錄的 `README.md`、`docs/guide.md` 和本文件，旁邊各有一份繁體中文翻譯（`.zh-TW.md`）；兩者不一致時以英文版為準。修改任一份時，在同一個 pull request 裡同步修改另一份。
- **每次 push 前：** 任何檔案都不能含個人資料、金鑰、密碼、私有主機名稱或機器識別資訊。拒收規則守護的是資料庫的資料，不是這個 repo。

