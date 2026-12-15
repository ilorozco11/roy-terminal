# Roy Terminal · Build, CI và dashboard

Roy là chương trình Go chạy trực tiếp trên Windows x64 (ConPTY) hoặc Linux x64 (PTY). Không cần WSL, Node, tmux hay Herdr để chạy Roy. Claude Code, Codex và OpenSSH là CLI bên ngoài: cài riêng nếu cần. Bản Windows không phải trình giả lập Linux.

## Thay đổi 0.4.0

- Session Hub trong TUI: đi đến từng ô, tìm nhanh, lọc trạng thái Claude và chọn dự án.
- Kiểm tra lại trước khi nối phiên; yêu cầu trùng trả về ô có sẵn. Không đổi hợp đồng API v1.
- Kịch bản kiểm thử bổ sung dùng hai CLI giả và PTY Linux. Không bổ sung thư viện; bản này vẫn dùng các module Go trong go.mod.

## Dùng bản đã biên dịch

Giải nén và kiểm tra SHA-256 trước khi chạy. Với gói tải từ GitHub Actions, so sánh với tệp `roy.exe.sha256` hoặc `roy.sha256`. Checksum kiểm tra lỗi truyền tệp, không phải chữ ký xác minh nhà phát hành.

```powershell
# Windows x64, PowerShell
Get-FileHash .\roy.exe -Algorithm SHA256
.\roy.exe --version
.\roy.exe doctor
.\roy.exe tui
```

```sh
# Linux x64. GitHub Actions có thể không giữ quyền thực thi khi giải nén.
sha256sum -c roy.sha256
chmod +x roy
./roy --version
./roy doctor
./roy tui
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

## Build từ mã nguồn

Cài đúng phiên bản Go ghi ở `go.mod`. Chạy từ thư mục gốc. Các lệnh dưới đây dùng Go nguyên bản của hệ điều hành đích; lần đầu cần mạng để tải module. Python 3.11+ chỉ cần cho smoke test. Không cần truy cập tài khoản Claude/Codex.

```sh
go mod download
go mod verify
go run scripts/notices.go -check
go vet -buildvcs=false -mod=readonly ./...
go test -buildvcs=false -mod=readonly -count=1 -timeout=90s ./...
```

```powershell
# Windows x64
$env:CGO_ENABLED = "0"
New-Item -ItemType Directory -Force dist | Out-Null
go build -mod=readonly -buildvcs=false -trimpath -ldflags="-s -w" -o dist/roy.exe .
python scripts/smoke.py dist/roy.exe
```

```sh
# Linux x64
mkdir -p dist
CGO_ENABLED=0 go build -mod=readonly -buildvcs=false -trimpath -ldflags="-s -w" -o dist/roy .
python3 scripts/smoke.py ./dist/roy
python3 tests/verify_native.py ./dist/roy
python3 tests/verify_restore.py ./dist/roy
```

Thay đổi module thì chạy `go mod tidy`, `go run scripts/notices.go`, xem lại diff và phân phối kèm `THIRD_PARTY_NOTICES.txt`. Tiện ích này duyệt hợp của hai cây phụ thuộc runtime Linux và Windows; không tự kiểm tra chính sách giấy phép cho từng dự án.

## GitHub Actions

`.github/workflows/ci.yml` chạy kiểm tra trên Ubuntu và Windows khi push nhánh, mở/cập nhật PR hoặc chạy thủ công. Mỗi hệ điều hành tự biên dịch executable và chạy kiểm thử PTY bằng tiến trình con thật: kiểm tra thiết bị terminal, nhập, đổi kích thước, thoát và lọc mã API. Smoke test kiểm tra CLI và API trên HOME tạm. Linux chạy thêm các bài kiểm thử đầu cuối trong `tests/verify_native.py` và `tests/verify_restore.py`. Bài thứ hai gọi luôn bộ Session Hub; có thể chạy riêng bằng `python3 tests/verify_claude_picker.py ./dist/roy`.

Artifact ZIP Windows và tar.gz Linux được giữ 2 ngày cho push nhánh mặc định, chạy thủ công hoặc tag phiên bản được bảo vệ. Kiểm tra tệp .sha256 cạnh gói trước khi giải nén. CI thông thường chỉ có quyền đọc nội dung. Riêng bước tạo bản nháp cần quyền ghi sau khi kiểm tra tag được bảo vệ dạng `vX.Y.Z` khớp phiên bản binary, commit đã vào nhánh mặc định, cả hai job native thành công và tên, checksum hai gói đúng. Cấu hình môi trường `release` với reviewer bắt buộc trong GitHub nếu cần duyệt trước khi tạo bản nháp. Không tự công bố, ký số hay triển khai.

Tạo được PE x64 từ Linux không chứng minh đã chạy trên Windows. Kiểm tra IME, giao diện, phím tắt và CLI đăng nhập thật trên máy đích theo `tests/ACCEPTANCE-NATIVE.md` (hoặc `ACCEPTANCE-NATIVE.md` trong gói).
