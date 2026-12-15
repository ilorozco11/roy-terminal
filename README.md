# Roy Terminal 0.3

Mở Claude Code, Codex, shell và SSH trong cùng một cửa sổ terminal. Chia màn hình để theo dõi nhiều việc, tách giao diện khi cần rời máy rồi quay lại đúng ô. **Windows chạy ConPTY, Linux chạy PTY riêng.** Không cần WSL, tmux hay Herdr.

Roy là trình quản lý terminal trên máy của bạn. Roy không cài mô hình, không cấp tài khoản AI và không chuyển chương trình Linux thành ứng dụng Windows. Muốn dùng công cụ chỉ có trên Linux từ Windows, hãy mở SSH tới máy Linux của bạn.

## Chạy lần đầu

Dùng bản x64 đúng hệ điều hành, mở thư mục chứa tệp đã giải nén trong terminal và đối chiếu SHA-256 với bản phát hành tin cậy trước khi chạy. Nếu có mã nguồn thay vì tệp thực thi, xem [BUILD.md](BUILD.md).

**Windows, PowerShell trong Windows Terminal:**

```powershell
Get-FileHash .\roy.exe -Algorithm SHA256
.\roy.exe doctor
.\roy.exe tui
```

**Linux, terminal tương tác:**

```sh
sha256sum ./roy
chmod +x ./roy
./roy doctor
./roy tui
```

Có thể dùng shell ngay, kể cả khi `doctor` báo `claude` hoặc `codex` là `not detected`. Để mở agent, cài và đăng nhập CLI tương ứng trên chính máy đó. `doctor` chỉ kiểm tra có tìm được chương trình, không kiểm tra đăng nhập, phiên bản hay hạn mức.

Phần dưới viết ngắn là `roy`. Nếu chưa đưa vào PATH, thay bằng `.\roy.exe` hoặc `./roy` khi đang ở thư mục chứa tệp; từ nơi khác, dùng đường dẫn tuyệt đối.

### Thử trong một phút

1. Trong ô đầu, chạy `pwd` (PowerShell hoặc Linux). Nhấn **Ctrl+B**, nhả ra, rồi nhấn **v** để mở thêm shell bên phải.
2. Nhấn **Ctrl+B**, rồi **Tab**. Dấu `>` chuyển sang ô nhận bàn phím. Thử **Ctrl+B**, rồi **z** hai lần để phóng to và thu lại.
3. Nhấn **Ctrl+B**, rồi **q**. Giao diện đóng, các ô vẫn chạy trong tiến trình nền.
4. Ở terminal bên ngoài, chạy `roy status`; lấy mã ô, ví dụ `P2`, rồi chạy `roy focus P2`. Nếu không cần chọn ô, chạy `roy tui`.
5. Khi xong, thoát các chương trình như bình thường. **Ctrl+B**, rồi **x** đóng ô đang chọn. Đóng ô cuối cùng cũng kết thúc phiên Roy.

> **Đừng dùng `roy stop` để tạm rời máy.** Lệnh này đóng tất cả ô do Roy quản lý, kể cả ở tab và workspace khác, không hỏi lại. Hãy lưu việc trước. Lệnh không thay thế quy trình dừng dịch vụ nền độc lập hay công việc trên máy SSH.

## Phím tắt

Nhấn **Ctrl+B** trước **mỗi** phím trong bảng. Chữ hoa và chữ thường khác nhau.

| Phím tiếp theo | Tác dụng |
|---|---|
| `?` | Mở trợ giúp; nhấn một phím để quay lại |
| `v` / `-` | Chia ô, thêm shell bên phải / bên dưới |
| `Tab` / `h j k l` | Sang ô kế / đi trái, xuống, lên, phải |
| `+` / `_` | Nới / thu ô trong phần chia gần nhất |
| `z` | Phóng to ô hoặc trở lại bố cục chia |
| `[` / `]` | Xem các dòng cũ hơn / mới hơn của ô đang chọn |
| `c` / `a` / `o` | Tab mới: shell / Claude Code / Codex |
| `n` / `p` / `1`…`9` | Tab sau / trước / theo vị trí trong workspace |
| `N` / `w` | Workspace mới với shell / sang workspace kế tiếp |
| `s` | Lưu bố cục, không lưu lệnh hay nội dung màn hình |
| `q` hoặc `d` | Tách giao diện, giữ các ô |
| `x` | Đóng ô, kể cả khi chương trình chưa thoát |
| `Ctrl+B` | Gửi chính tổ hợp Ctrl+B vào ứng dụng |

Mỗi tài khoản máy có một phiên Roy với tối đa **32 ô** và chỉ **một giao diện tương tác** tại một thời điểm. Nếu gặp `Already attached`, tách bằng Ctrl+B rồi q ở cửa sổ cũ trước. Không mở Roy lồng trong một ô Roy. Ô đã thoát còn hiện `exited` cho tới khi bạn đóng nó.

## Làm việc theo dự án

Từ terminal ngoài Roy, đứng ở thư mục gốc của dự án tin cậy, đăng ký lần đầu:

```text
roy add shop .
roy projects
roy claude shop
```

Sau khi tách bằng Ctrl+B rồi q, chạy `roy codex shop` hoặc `roy shell shop` để thêm một tab. Có thể bỏ tên dự án để dùng thư mục hiện tại. `roy tui shop` chỉ dùng thư mục đã đăng ký khi **khởi tạo**; nếu đã có phiên, lệnh nối lại phiên đó thay vì tự đổi dự án. Chia ô hoặc mở tab bằng phím tắt dùng thư mục **khởi chạy** của ô, không bám theo mọi lần `cd`.

- Tên dự án dài 1–64 ký tự, bắt đầu bằng chữ Latin không dấu hoặc chữ số, sau đó có thể thêm `-` và `_`. Dùng dấu nháy kép quanh đường dẫn chứa khoảng trắng. Windows dùng đường dẫn ổ đĩa cục bộ.
- `roy ssh user@host` mở ứng dụng SSH đã cài trong tab. Dùng tên máy có trong cấu hình SSH nếu cần cổng hoặc khóa riêng. Phím chia ô vẫn mở shell **trên máy cục bộ**.
- Để dùng lại cách chia màn hình sau khi khởi động lại, trước đó nhấn Ctrl+B rồi s. Khi **không còn phiên Roy**, vào thư mục mong muốn và chạy `roy restore`. Tất cả ô đều là **shell mới trong thư mục này**, không phải chương trình hay lịch sử cũ.

## Tìm và tiếp tục hội thoại

**Ba danh sách phục vụ ba việc khác nhau:** `roy projects` liệt kê thư mục đã đăng ký, `roy status` liệt kê ô Roy, `roy list` kết hợp phiên Claude cục bộ với tên tệp lịch sử. `roy list shop` lọc không phân biệt hoa thường; `roy list waiting` giúp tìm phiên đang cần trả lời. Danh sách này có thể chứa đường dẫn và mã phiên riêng tư.

Dùng hành động ghi trên từng dòng của `roy list`. Thay `SHORT_ID` và `UUID` bằng giá trị thực, không nhập nguyên chữ mẫu.

| Hành động | Cách xử lý |
|---|---|
| `observe` | Chỉ theo dõi. Nếu ô do Roy giữ, quay về bằng `roy focus P1` theo mã trong `roy status`; nếu không, dùng terminal gốc. |
| `attach` | `roy attach SHORT_ID` nối vào Claude nền đủ điều kiện qua CLI của Claude. Mã ngắn này khác mã ô Roy và UUID. |
| `bind` | Xác nhận đúng thư mục rồi chạy `roy bind UUID shop` và xem lại `roy list`. Thao tác này chỉ lưu liên kết, không khởi chạy Claude. |
| `resume` | `roy resume UUID` mở lại hội thoại Claude đủ điều kiện. Không khôi phục tiến trình shell cũ. |

Thư mục Claude phải khớp thư mục hiện tại hoặc một dự án đã đăng ký. Nếu kiểm tra phiên đang chạy không đáng tin cậy, Roy chặn cả `attach` lẫn `resume`. Kiểm tra `roy doctor` và khả năng chạy `claude agents --json --all` ở terminal ngoài; không công khai kết quả thô. Roy chỉ đọc tên tệp lịch sử dạng UUID trong `CLAUDE_CONFIG_DIR/projects` (mặc định `~/.claude/projects`), không mở nội dung hội thoại để đoán dự án.

**Codex:** dùng `roy codex-resume UUID shop` khi đã biết đúng UUID và dự án. Lệnh này chuyển yêu cầu cho Codex; Roy chưa có danh sách lịch sử và bộ kiểm tra trùng phiên Codex tương đương Claude.

## Bảng theo dõi cục bộ và API

Mở cửa sổ terminal thứ hai, chạy `roy serve`, rồi tự mở **http://127.0.0.1:47832/** trên cùng máy. Dán mã tạm in trong cửa sổ đó vào ô **Mã truy cập**. Nếu cổng bận, chạy chẳng hạn `roy serve 47833` và dùng URL được in ra. Ctrl+C trong cửa sổ chạy `serve` dừng bảng, không dừng daemon giữ ô.

- Bảng **chỉ đọc**, không có chức năng nhập lệnh. Khi đang hiển thị, bảng cập nhật khoảng 2,5 giây một lần. Dấu ● là ô được chọn, không phải bằng chứng agent đang suy luận.
- Mã tạm được sinh khi stderr là terminal và chưa đặt `ROY_API_TOKEN`. Nếu chạy không tương tác, cung cấp biến này qua môi trường riêng của `serve`: 32–256 ký tự ngẫu nhiên thuộc `A-Z a-z 0-9 _ -`, không có dấu `=`. Mã tự cung cấp không được in lại. Không gửi mã trong URL, log hay ảnh chụp.
- Gọi **GET** trên đúng địa chỉ IPv4 và cổng đã in, không thêm query string. Cả hai API yêu cầu header `Authorization: Bearer <mã>`. Không mở cổng ra LAN hoặc Internet.

| Endpoint | Ý nghĩa |
|---|---|
| `/health` | Kiểm tra HTTP và xác thực; không chứng minh daemon đang chạy |
| `/api/v1/sessions` | Danh sách ô Roy, dùng chung kết quả tối đa một giây; không có nội dung, thư mục hay UUID Claude/Codex |

Ví dụ dữ liệu minh họa:

```json
{
  "version": 1,
  "source": "roy",
  "generatedAt": "2026-12-15T00:00:00Z",
  "total": 1,
  "sessions": [
    {"id":"P1","provider":"shell","status":"running","workspace":"W1","tab":"T1","active":true}
  ]
}
```

`output` nghĩa là ô vừa có đầu ra, `running` nghĩa là tiến trình chưa thoát, `exited` là đã thoát. Không dùng các trạng thái này để kết luận tác vụ đã thành công. Lỗi 401: kiểm tra mã. Lỗi 403: dùng đúng địa chỉ in ra, không thay bằng `localhost` hoặc truy cập từ trang khác. Lỗi 503: mở `roy tui` ở terminal khác và kiểm tra `roy status`.

## Khi không tìm thấy CLI

Windows ưu tiên `pwsh.exe`, rồi `powershell.exe`, sau cùng `cmd.exe`. Linux ưu tiên `$SHELL` hợp lệ rồi `/bin/sh`. Có thể chỉ định đường dẫn tuyệt đối tới tệp thực thi tin cậy qua `ROY_SHELL_BIN`, `ROY_CLAUDE_BIN`, `ROY_CODEX_BIN` hoặc `ROY_SSH_BIN`. Trên Windows, dùng tệp `.exe`, không nhập cả chuỗi lệnh hoặc tệp `.cmd`.

Nếu bản npm chỉ có shim Windows, xem [điều kiện nhận diện Node và giới hạn thực tế](HERDR-PARITY.md). Đặt biến trước khi khởi động daemon. Thay đổi PATH ở cửa sổ mới không cập nhật daemon đang chạy; chỉ khởi động lại sau khi đã lưu việc và chủ động đóng các ô.

Xem thêm [cách build và kiểm thử](BUILD.md), [so sánh với Herdr và phạm vi hỗ trợ](HERDR-PARITY.md), cùng `THIRD_PARTY_NOTICES.txt` cho thư viện kèm theo.
