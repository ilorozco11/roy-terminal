# Kiểm thử Roy Terminal độc lập, không cài Herdr

> **0.4.1 · Zero preview, bản thử nghiệm riêng.** Không dùng module Go ngoài thư viện chuẩn. Cần Windows x64 có ConPTY hoặc Linux x64 có PTY. Claude Code, Codex và SSH cài riêng nếu dùng. Gói Windows từ CI chưa ký. Bài kiểm thử tự động ConPTY không thay thế kiểm tra tương tác Windows Terminal, IME và tài khoản agent thật.
>
> **Trước khi thử:** dùng tài khoản máy riêng hoặc bảo đảm không còn daemon Roy cũ. Không dùng 'roy stop' khi còn tác vụ chưa lưu. Không giải nén chồng lên bản đang dùng. Bản này dùng chung thư mục trạng thái Roy, không tự nâng cấp daemon đang chạy.

> Kết quả, số đo của 0.3 nếu có bên dưới chỉ là mốc cũ, không áp dụng cho nhánh zero preview. Gói thử ở Actions giữ một ngày. Chỉ tag phiên bản hợp lệ trên main mới được phát hành trên GitHub Releases của repo riêng.

## Chạy trên Linux

Dùng máy/tài khoản test tách biệt, **không chạy với sudo**. Cần Python 3.11+,
`/bin/sh`, `stty`, PTY, loopback và quyền đọc thống kê process của chính mình.
Script không cần npm/pip, Claude, Codex, khóa API thật hay tài khoản dịch vụ.
Truyền đúng đường dẫn tới bản native Roy đã kiểm tra.

```sh
python3 tests/verify_native.py ./dist/roy
python3 tests/verify_native.py --bench --samples 100
python3 tests/verify_native.py ./dist/roy --bench --samples 100
```

Bộ test cấp HOME, XDG và thư mục dự án tiếng Việt tạm. Shell giả dùng
`/bin/sh` trong PTY thật, chỉ hiểu các lệnh kiểm thử. Thiết lập này kiểm tra
vận chuyển phím, màn hình và vòng đời tiến trình, không thay cho đăng nhập hay
chạy model thật. Script tự gọi `roy stop` trong HOME tạm ở cuối ca.

1. Nhập UTF-8, kiểm dữ liệu ở shell và bytes trả ra UI. Ngắt tác vụ bằng
   Ctrl+C rồi tiếp tục nhập. Resize cửa sổ, xác minh bằng `stty size` bên trong.
   Dán 129.408 byte chia 128 dòng (kiểm dữ liệu và thứ tự); xem lại
   scrollback rồi về dòng hiện tại. Đây là thử vận chuyển nhiều dòng,
   không chứng minh bracketed paste của mọi trình soạn thảo.
2. Chia dọc/ngang, chuyển ô, zoom, trả kích thước. Phím phải đến đúng một PID.
3. Chuyển tab, workspace, quay lại đúng ô. Tách rồi nối client, thử thêm
   đóng đột ngột tiến trình client riêng của ca kiểm thử; kiểm **PID +
   biến shell** thay vì chỉ thấy màn hình hoặc ID cũ.
4. API phải thấy các pane đang chạy, đúng một pane active; từ chối sai token,
   Host, Origin, yêu cầu cross-site và lệnh ghi; không trả terminal/path/token.
   Sau khi dừng daemon và hết hạn cache, API phải trả 503 thay vì dữ liệu cũ.
5. Đóng pane rồi thử nhập; không gửi tiếp vào pane đã đóng. Thử client thứ hai,
   không cho chiếm phím của client đang hoạt động.
6. Giả lập danh sách live và tệp lịch sử Claude. Kiểm tra chỉ quan sát phiên
   tương tác, không mở trùng, chặn dữ liệu không hợp lệ, kiểm argv/cwd của
   attach, bind, resume và không chạy ở thư mục đã bị thay bằng symlink.

7. Chạy riêng bộ Session Hub: `python3 tests/verify_claude_picker.py ./dist/roy`.
   Kiểm tra chuyển ô theo PID trên nhiều workspace, tìm đường dẫn tiếng Việt,
   tạo UUID mới, không mở trùng khi nối lại, nhận diện đổi hội thoại, không
   lộ nội dung, không mở nếu ID/PID/dự án thay đổi, đường dẫn là symlink,
   CLI lỗi hoặc dữ liệu không rõ. Bộ này cũng chạy sau bài verify_restore.

## Hiểu đúng kết quả tốc độ

Mỗi mức có 1, 5 hoặc 20 shell, một shell nhận phím, còn lại chờ. Dùng tab
riêng chứ không xếp 20 ô trên một màn hình. Đối chứng trực tiếp dùng cùng
shell đo bên dưới PTY, không qua Roy. Sau 5 lượt làm nóng, tính p50 và p95
(nearest rank) của độ trễ từ ghi lệnh đến nhận đủ marker qua PTY client.
Echo bị tắt, kết quả dài gấp đôi chuỗi gửi nên không nhầm với phím tự in.
Đây **không** phải số đo pixel xuất hiện trên màn hình, FPS, thời gian CLI
suy luận hay benchmark Windows.

`total_rss_mib` là tổng RSS của shell thử nghiệm, client và daemon Roy trực
tiếp làm cha của shell, không tính Python đo; `application_rss_mib` trừ phần
shell. Bộ nhớ chia sẻ có thể bị tính lặp. Đo lại ít nhất 3 lần trên cùng máy,
cùng bản build. Không dùng shell trần làm bằng chứng nhanh hơn Herdr.

Khi cần so với Herdr thật: dùng môi trường riêng có Herdr stable, cùng loại
terminal, kích thước 119×34, shell fixture, tải và số mẫu. Tắt onboarding,
kiểm tra cập nhật, đồng bộ hay plugin. Kiểm chứng từng pane đang hoạt động
và thu số liệu server lẫn client. Không so cold-start với attach, hoặc GUI
Herdr App với TUI. Script này **không khởi động hoặc tải Herdr**.

## Cổng nghiệm thu còn phải chạy thủ công

- **Windows 10/11, không WSL**: ConPTY, PowerShell 7/5.1, CMD, CLI native,
  IME Telex, paste nhiều dòng, Ctrl+C, resize, thu nhỏ/phóng to, đổi DPI;
  kiểm process tree không có wsl.exe. Kiểm clipboard, chuột và bàn phím riêng.
- **Đa phiên**: 2 repo trùng tên và 2 phiên cùng repo; kiểm nguồn live,
  mất agent provider, phiên ngoài chỉ đọc, Git worktree, tìm kiếm và lọc.
  Thiếu dữ liệu phải hiện rõ, không suy đoán agent 'done' từ việc im lặng.
- **Độ bền**: đóng cửa sổ Windows đột ngột, mất kết nối SSH, đăng nhập lại. Sau reboot,
  chỉ kiểm layout/cwd/focus và provider resume nếu hỗ trợ. Không tự chạy lại
  lệnh shell trước đó. Không đánh đồng restart với detach giữ nguyên PID.
- **Tải thật**: 1/5/20 pane xuất liên tục, paste, chọn văn bản, phím nóng
  trong editor toàn màn hình. Ghi CPU, RAM, số phím mất, p50/p95 và lỗi vẽ.
- **So theo phạm vi**: TUI có [cây workspace/tab/pane, chuột, agent](https://herdr.dev/tui/docs/concepts/)
  và [phân biệt detach/restore](https://herdr.dev/tui/docs/session-state/).
  [Herdr Core](https://herdr.dev/core/) còn có quan hệ cha/con, báo cáo,
  nhiều máy, giao thức trạng thái OSC 7501 và sự kiện. Test TUI nội bộ
  không chứng minh các khả năng đó. Xem [khác biệt trên Windows](https://herdr.dev/tui/docs/windows-beta/).

## Phạm vi kiểm thử bản 0.4.1

Chạy các lệnh trong [BUILD.md](../BUILD.md) ở đúng commit. Đối chiếu kết quả
CI theo từng hệ điều hành. Bài thử nâng cấp mô phỏng client hoặc daemon khác
IPC, không xác nhận chuyển giao tiến trình giữa hai bản. Dùng CLI giả để kiểm
tra chuyển ô theo mã pane thay vì suy đoán hội thoại Codex từ UUID lúc mở.
Bước đóng gói gọi `TestPackagedShell` riêng với tệp trích từ ZIP. Đọc log của
bước đó để xác nhận bài thử qua PTY/ConPTY không bị bỏ qua. Muốn kiểm chứng
trải nghiệm desktop vẫn cần các bước thủ công ở trên.

## Mốc đối chiếu cũ (Linux x64, bản thử 0.3.0)

Các số bên dưới và tệp benchmark đi kèm **không phải kết quả của bản 0.4.1**.

SHA-256 của binary: `6cad0e54fd7c70ca23d65476d9ca072ca4bad91befb904936fe75ddc7939bd28`.
Lấy trung vị của từng chỉ số qua 3 lượt × 100 mẫu/mức, xem dữ liệu
[benchmark-linux.ndjson](benchmark-linux.ndjson). Mặc định chỉ một tab đang
phát sinh I/O. Máy chủ chia sẻ có thể dao động; đây không phải cam kết hiệu năng.

| Số tab | p50 Roy, ms | p95 Roy, ms | p95 shell trần, ms | RSS Roy, MiB | RSS gồm shell, MiB |
|---:|---:|---:|---:|---:|---:|
| 1 | 0,295 | 0,539 | 0,035 | 20,84 | 21,61 |
| 5 | 0,293 | 0,515 | 0,036 | 25,78 | 29,64 |
| 20 | 0,297 | 0,457 | 0,066 | 41,00 | 56,48 |

Bản thử này đã qua `verify_native.py` với Linux PTY và CLI giả. Số đo không
đánh giá độ trễ của ứng dụng hiển thị, trợ lý AI, SSH hoặc ConPTY.
