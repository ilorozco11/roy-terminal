# Roy Terminal · Build, CI và dashboard

> **0.4.1 · Zero preview, bản thử nghiệm riêng.** Không dùng module Go ngoài thư viện chuẩn. Cần Windows x64 có ConPTY hoặc Linux x64 có PTY. Claude Code, Codex và SSH cài riêng nếu dùng. Gói Windows từ CI chưa ký. Bài kiểm thử tự động ConPTY không thay thế kiểm tra tương tác Windows Terminal, IME và tài khoản agent thật.
>
> **Trước khi thử:** dùng tài khoản máy riêng hoặc bảo đảm không còn daemon Roy cũ. Không dùng 'roy stop' khi còn tác vụ chưa lưu. Không giải nén chồng lên bản đang dùng. Bản này dùng chung thư mục trạng thái Roy, không tự nâng cấp daemon đang chạy.

Roy là chương trình Go chạy trực tiếp trên Windows x64 (ConPTY) hoặc Linux x64 (PTY). Không cần WSL, Node, tmux hay Herdr để chạy Roy. Claude Code, Codex và OpenSSH là CLI bên ngoài: cài riêng nếu cần. Bản Windows không phải trình giả lập Linux.

## Thay đổi 0.4.1

- Dùng `roy build-info` kiểm tra IPC 6. Không dùng chung daemon với các bản cũ. Phiên đang chạy vẫn cần bản cũ để lưu việc và đóng ô.
- Roy xác minh lại phiên Claude trước khi nối. Với Codex, UUID lúc mở không chứng minh ô nào đang giữ cuộc trò chuyện, nên Roy không tự chọn ô theo UUID. API v1 không thay đổi.
- Khi còn ô Codex đang chạy trong Roy, hãy chọn ô đó trực tiếp. Roy từ chối `codex-resume` trong trường hợp này; mở ô Codex mới vẫn được.
- Khi chương trình chính thoát, Roy ngừng nhận phím rồi đợi tối đa một giây để đọc nốt đầu ra. Việc này không giữ các tiến trình con chạy dài sau khi chương trình chính đã thoát.

## Dùng bản đã biên dịch

Giải nén và kiểm tra SHA-256 trước khi chạy. Với gói thử nghiệm, so sánh với tệp `roy.exe.sha256` hoặc `roy.sha256`. Checksum kiểm tra lỗi truyền tệp, không phải chữ ký xác minh nhà phát hành.

```powershell
# Windows x64, PowerShell
Get-FileHash .\roy.exe -Algorithm SHA256
.\roy.exe --version
.\roy.exe doctor
.\roy.exe
```

```sh
# Linux x64. Kiểm tra quyền thực thi sau khi giải nén.
sha256sum -c roy.sha256
chmod +x roy
./roy --version
./roy doctor
./roy
```

Trên Windows, Roy dựa vào ACL riêng của hồ sơ người dùng để bảo vệ `%USERPROFILE%\.roy-terminal\native\endpoint.json` chứa khóa IPC. Không đặt thư mục này trên ổ dùng chung, đồng bộ hoặc cấp quyền đọc cho tài khoản khác. Khóa IPC và mã chỉ đọc của dashboard là hai thông tin khác nhau.

## Theo dõi tại máy

1. Giữ phiên TUI. Trong **cửa sổ terminal khác**, chạy `.\roy.exe serve` hoặc `./roy serve`. Cổng mặc định 47832; để đổi, ví dụ `roy serve 47833`.
2. Mở URL mà Roy vừa in, mặc định <http://127.0.0.1:47832/>. Khi không đặt biến môi trường, Roy tạo mã ngẫu nhiên mới mỗi lần khởi động và chỉ in mã ra terminal tương tác. Dán mã vào ô **Mã truy cập**, không đưa vào URL hay gửi cho người khác.
3. Bảng cập nhật khoảng 2,5 giây/lần khi đang hiển thị. Bấm **Khóa** để xóa dữ liệu và mã trong trang. Đóng hoặc tải lại trang cũng cần nhập lại mã. Dừng **riêng** máy chủ web bằng Ctrl+C. Muốn thu hồi mã tự sinh, dừng rồi chạy lại máy chủ. Không dùng `roy stop` để tắt bảng vì lệnh đó dừng các phiên terminal.

Bảng này chỉ phản ánh các ô terminal do Roy quản lý, không phải toàn bộ lịch sử Claude. Dùng `roy list` trong terminal để xem danh sách phiên Claude. Trạng thái `output` nghĩa là ô vừa nhận dữ liệu, không chứng minh mô hình đang suy luận; `running` nghĩa là tiến trình còn sống; `exited` nghĩa là đã thoát. Các mã W/T/P là mã của Roy, không phải ID hội thoại và có thể đổi sau khi khởi động lại.

## API chỉ đọc

Chỉ lắng nghe IPv4 loopback. Không đưa máy chủ qua tunnel, proxy công khai hay chuyển tiếp cổng. Dùng đúng Host `127.0.0.1:PORT`. Phần giao diện tĩnh không mang dữ liệu; cả hai endpoint sau đều cần `Authorization: Bearer <token>`. Không hỗ trợ CORS, phương thức ghi, điều khiển bàn phím hoặc tệp transcript.

- `GET /health`: sức khỏe máy chủ HTTP, không khẳng định daemon đang chạy.
- `GET /api/v1/sessions`: `version`, `source` (= `roy`), `generatedAt` UTC, `total`, `sessions`. Mỗi ô chỉ có `id`, `workspace`, `tab`, `provider`, `status`, `active`. Có thể dùng chung ảnh chụp dữ liệu trong 1 giây. Nếu không kết nối được daemon hoặc dữ liệu không hợp lệ, trả HTTP 503 thay vì tự tạo phiên hay trả danh sách trống.
- Mã lỗi: 401 thiếu/sai mã, 403 nguồn không hợp lệ, 404 đường dẫn lạ hoặc có query, 405 sai phương thức. So với bản 0.2, URL vẫn như cũ nhưng phải thêm token và cập nhật trình đọc theo các trường mới.

Nếu chạy tự động hoặc chuyển hướng stderr, cấp `ROY_API_TOKEN` chứa 32–256 ký tự base64url không có dấu `=`. Tạo bằng bộ sinh ngẫu nhiên an toàn, không dùng mật khẩu cá nhân; chỉ cấp cho tiến trình cần truy cập. Roy không in lại giá trị được cấp. Ví dụ từ ứng dụng nội bộ, dùng Python đọc mã từ biến môi trường và tắt proxy:

```python
import json, os, urllib.request
url = 'http://127.0.0.1:47832/api/v1/sessions'
req = urllib.request.Request(url, headers={'Authorization': 'Bearer ' + os.environ['ROY_API_TOKEN']})
client = urllib.request.build_opener(urllib.request.ProxyHandler({}))
with client.open(req, timeout=8) as response:
    print(json.load(response)['total'])
```


## Build ngoại tuyến từ mã nguồn

Dùng Go 1.27.5 đúng kiến trúc. Python 3.11+ chỉ cần cho kiểm thử tự động. Không cần tải module ngoài. Trên Linux x64:

```sh
export GOWORK=off GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0
go mod tidy -diff
go list -m all
go run -mod=readonly scripts/notices.go -check
go vet -mod=readonly ./...
go test -mod=readonly -count=1 -timeout=120s ./...
mkdir -p dist
go build -mod=readonly -buildvcs=false -trimpath -ldflags="-s -w" -o dist/roy .
go version -m dist/roy
python3 -B scripts/smoke.py ./dist/roy
python3 -B tests/verify_native.py ./dist/roy
python3 -B tests/verify_restore.py ./dist/roy  # gồm cả verify_claude_picker.py
python3 -B tests/verify_codex_picker.py ./dist/roy
go build -mod=readonly -buildvcs=false -trimpath -ldflags="-s -w -X main.ipcABI=5" -o dist/roy-incompatible .
python3 -B tests/verify_upgrade.py ./dist/roy ./dist/roy-incompatible
```

Trên Windows x64, trong PowerShell:

```powershell
$env:GOWORK="off"; $env:GOTOOLCHAIN="local"; $env:GOPROXY="off"; $env:CGO_ENABLED="0"
go mod tidy -diff
go list -m all
go run -mod=readonly scripts/notices.go -check
go vet -mod=readonly ./...
go test -mod=readonly -count=1 -timeout=120s ./...
New-Item -ItemType Directory -Force dist | Out-Null
go build -mod=readonly -buildvcs=false -trimpath -ldflags="-s -w" -o dist/roy.exe .
go version -m dist/roy.exe
python -B scripts/smoke.py dist/roy.exe
```

Kỳ vọng `go list -m all` chỉ có roy-terminal; `go version -m` không có dòng dep. CI kiểm tra trên Linux và Windows. Với push vào nhánh preview/zero-deps hoặc chạy thủ công, tải artifact chưa ký trong 1 ngày. PR chạy thử đường đóng gói release, giữ hai artifact ứng viên trong 1 ngày nhưng không đăng Release. Việc cài toolchain và GitHub Actions có thể cần mạng; mã Go tự biên dịch ngoại tuyến khi đã có compiler. Không tự suy ra CI đã chạy từ việc có file workflow.

## Phát hành qua tag

1. Đặt `const version` trong `main.go` và cập nhật tài liệu cho phiên bản mới. Gộp thay đổi vào `main`, đợi CI xanh. Tag phải là **vX.Y.Z** khớp chính xác với phiên bản trong tệp chạy, không có số 0 thừa hay hậu tố.
2. Ví dụ dưới đây chỉ dùng khi `origin/main` đã chứa workflow này, phiên bản là **0.4.1** và tag chưa tồn tại. Kiểm tra commit trước khi tạo tag.

   ```sh
   git fetch origin main
   git log -1 --oneline origin/main
   git tag -a v0.4.1 origin/main -m "Roy Terminal 0.4.1"
   git push origin refs/tags/v0.4.1
   ```

3. Trong **Actions**, chờ cả Windows x64 và Linux x64 qua kiểm thử và job **Publish verified native packages** hoàn tất. Job này chỉ chạy khi push tag mới, kiểm tra commit thuộc lịch sử `main` và tag chưa bị chuyển. Push nhánh, PR và **Run workflow** không phát hành.
4. Trong [Releases](https://github.com/ilorozco11/roy-terminal/releases), chọn **Assets**. Windows tải thẳng `roy.exe`; hoặc tải `Roy-Terminal-vX.Y.Z-windows-x64.zip` hay `Roy-Terminal-vX.Y.Z-linux-x64.zip` để có tài liệu. Mỗi tệp có bản đối chiếu `.sha256`. Cần quyền đọc repo riêng. Tệp chưa ký; không bỏ qua cảnh báo bảo mật.

CI không ghi đè Release hay bản nháp có sẵn. GitHub CLI tạo nháp, tải tệp rồi mới công bố. Nếu gián đoạn, kiểm tra nháp và các tệp trước khi xử lý. Chỉ chạy lại **Re-run all jobs** khi tag vẫn đúng commit và không có Release/nháp trùng. Với mã nguồn sửa mới, tăng phiên bản và tạo tag mới, không di chuyển tag cũ.

## Gói preview có thể tái lập

Trong Actions, chọn lần chạy thành công trên đúng commit, tải artifact theo hệ điều hành và giải nén lớp ZIP ngoài. Xác minh SHA-256 của ZIP bên trong với tệp cùng tên đuôi `.sha256`. Giải nén ZIP này vào thư mục mới, đối chiếu `build-info.json` và `roy build-info`: revision phải trùng SHA 40 ký tự của checkout, backend là `stdlib-preview`, IPC là `6`. Gói **chưa ký** (`signed: false`); checksum không thay thế xác minh nguồn tải. `--version` vẫn chỉ in phiên bản để tương thích với công cụ cũ.

Tái lập từ **checkout Git sạch, đúng commit**, Go như go.mod và Python 3.13. Giữ các biến build ngoại tuyến ở trên. Dùng shell bash trên Linux x64 hoặc Git Bash trên Windows x64:

```bash
export GITHUB_SHA="$(git rev-parse HEAD)"
exe=roy; if [ "$(go env GOOS)" = windows ]; then exe=roy.exe; fi
mkdir -p dist
go build -mod=readonly -buildvcs=false -trimpath -ldflags="-s -w -X main.buildRevision=$GITHUB_SHA" -o "dist/$exe" .
python -B tests/verify_package.py
python -B scripts/package_preview.py "dist/$exe"
(cd dist/packages && sha256sum --check *.sha256)
```

Để thử đúng cách đóng gói Release mà không đăng lên GitHub, thêm `--release-tag v0.4.1` vào lệnh `package_preview.py` ở trên khi tệp chạy báo phiên bản 0.4.1. Khi đó `build-info.json` có `channel: release`, còn backend của phiên bản này vẫn là `stdlib-preview`.

Script đóng gói cần Go trên máy đích để chạy `TestPackagedShell` với **chính tệp vừa giải nén**. Nó mở Roy không đối số trong PTY với `/bin/sh` (Linux) hoặc ConPTY với `cmd.exe` (Windows), kiểm tra phản hồi từ shell, tách bằng Ctrl+B q rồi kiểm tra ô còn chạy qua API v1. Lệnh `go test ./...` riêng lẻ bỏ qua bài này khi không có tệp đóng gói; không đặt `ROY_PACKAGED_EXE` bằng tay. Người dùng chỉ chạy Roy không cần cài Go hay Python.

CI so sánh hai lần build và kiểm thử lại binary trích từ gói. ZIP bên trong dùng thứ tự, quyền và mốc thời gian cố định, không nén; lớp lưu trữ của Actions có nén và không thuộc checksum này. Build trực tiếp không truyền revision sẽ ghi `local`, không phải artifact của CI.

## Giới hạn

Tách client chỉ giữ tiến trình nếu daemon vẫn còn. Khôi phục bố cục mở shell mới. API v1 chỉ đọc metadata các pane Roy, không phải toàn bộ phiên nhà cung cấp. VT nội bộ ưu tiên thao tác CLI và không phải triển khai trọn chuẩn xterm hoặc quy tắc phân đoạn Unicode; cần thử các ký tự đặc biệt, phím và ứng dụng toàn màn hình thực tế. Không dùng benchmark cũ để kết luận về bản mới.
