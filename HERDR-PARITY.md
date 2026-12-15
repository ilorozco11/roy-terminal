# Roy Terminal 0.4 và Herdr: dùng được đến đâu?

> **0.4.1 · Zero preview, bản thử nghiệm riêng.** Không dùng module Go ngoài thư viện chuẩn. Cần Windows x64 có ConPTY hoặc Linux x64 có PTY. Claude Code, Codex và SSH cài riêng nếu dùng. Gói Windows từ CI chưa ký. Bài kiểm thử tự động ConPTY không thay thế kiểm tra tương tác Windows Terminal, IME và tài khoản agent thật.
>
> **Trước khi thử:** dùng tài khoản máy riêng hoặc bảo đảm không còn daemon Roy cũ. Không dùng 'roy stop' khi còn tác vụ chưa lưu. Không giải nén chồng lên bản đang dùng. Bản này dùng chung thư mục trạng thái Roy, không tự nâng cấp daemon đang chạy.

> Kết quả, số đo của 0.3 nếu có bên dưới chỉ là mốc cũ, không áp dụng cho nhánh zero preview. Gói thử ở Actions giữ một ngày. Chỉ tag phiên bản hợp lệ trên main mới được phát hành trên GitHub Releases của repo riêng.

So sánh với **[Herdr TUI](https://herdr.dev/tui/)**, không phải Herdr App, Herdr Core hay một dự án khác có tên gần giống. Roy có bộ quản lý terminal riêng viết bằng Go. Tài liệu này mô tả hành vi của mã nguồn 0.4, không phải cam kết tương thích giao thức, phím tắt hoặc tốc độ ngang Herdr.

## Chọn đúng thao tác

| Bạn muốn | Dùng trong Roy | Giới hạn |
|---|---|---|
| Tạm rời rồi quay lại đúng tiến trình | Ctrl+B rồi q, sau đó `roy tui` hoặc `roy focus P2` | Chỉ khi daemon và ô đó vẫn còn. Mỗi lần chỉ một giao diện nhập liệu. |
| Chạy thêm agent mà vẫn giữ shell | Ctrl+B rồi a hoặc o. Muốn chia đôi thì dùng v hoặc - rồi chạy CLI trong shell mới. | Tên loại ô là chương trình **lúc mở**. Chạy Claude trong shell không biến loại ô của dashboard thành Claude. |
| Chọn nhanh phiên cần trả lời | [Ctrl+B g](https://herdr.dev/tui/docs/keyboard/) rồi b; Enter để chuyển tới ô hoặc nối phiên đủ điều kiện. | Cập nhật sau mỗi lần dò khoảng 5 giây khi Hub mở. Roy không tự duyệt yêu cầu. |
| Tiếp quản Claude đang chạy nền | `roy attach SHORT_ID` khi dòng đó cho phép `attach` | Dùng khả năng của Claude Code, không chiếm bàn phím terminal ngoài. Phiên ngoài dạng `interactive` chỉ quan sát. |
| Tiếp tục sau khi tiến trình đã mất | `roy resume UUID` nếu đủ điều kiện; `roy codex-resume UUID NAME` với dự án đã đăng ký khi không còn ô Codex đang chạy trong Roy | CLI khôi phục hội thoại theo hỗ trợ của nó, không phục hồi biến shell, SSH hay tiến trình cũ. |
| Dùng lại bố cục | Ctrl+B rồi s, sau đó `roy restore` khi không còn phiên Roy | Một bản lưu thủ công: workspace, tab, tỉ lệ, lựa chọn và zoom. Mở shell mới ở thư mục hiện tại cho **mọi** ô. Không lưu lệnh, thư mục cũ, màn hình hay ID agent trong bố cục. |
| Theo dõi mà không nhập lệnh | `roy status` hoặc bảng chỉ đọc của `roy serve` | Chỉ các ô do Roy quản lý. Không tự nối vào Roy Agent Studio, không phải mọi hội thoại từ nhà cung cấp. |
| Dùng máy Linux khác | `roy ssh user@host` | Chỉ mở SSH, không cài server từ xa, không đồng bộ sidebar nhiều máy hay tự nối lại sau mất mạng. |

[Herdr phân biệt tách giao diện, khôi phục màn hình, tiếp tục agent và bàn giao tiến trình khi nâng cấp](https://herdr.dev/tui/docs/session-state/). Roy 0.4 chưa bàn giao PTY khi nâng cấp, không tự tiếp tục agent từ bố cục, không khôi phục màn hình từ đĩa. Hãy kết thúc công việc trước khi thay binary hoặc dừng daemon.

## Phạm vi còn thiếu so với Herdr TUI

- **Bố cục:** Roy dùng bàn phím. Chưa có kéo thả chuột, sidebar đa máy hay đổi tên trực tiếp trong TUI. Tối đa 32 ô tính cả các ô `exited` chưa đóng. Mỗi ô có vùng cuộn trong RAM tối đa 300 dòng. Nếu khung quá nhỏ, Roy có thể chỉ hiện ô đang chọn; mở rộng cửa sổ trước khi thử chia tiếp.
- **Theo dõi agent:** Roy không nhận diện mọi CLI qua nội dung màn hình. Không có bộ tích hợp hook đa nhà cung cấp như [Herdr](https://herdr.dev/tui/docs/integrations/). Không suy ra số token, chi phí, lần phê duyệt, quan hệ cha/con hay kết quả kiểm thử từ trạng thái một ô.
- **Dự án:** alias trỏ tới thư mục cục bộ đã tồn tại, không tạo nhánh hoặc Git worktree. Có thể đăng ký từng thư mục worktree bằng tên riêng. Các ô cùng thư mục có thể sửa cùng tệp.
- **Điều khiển từ xa:** API HTTP của Roy không thay thế [socket API của Herdr](https://herdr.dev/tui/docs/socket-api/). Không gửi phím, đọc nội dung terminal, cài plugin hay mở phiên từ trình duyệt. Không mở cổng điều khiển ra mạng.

## Nhận diện Claude và Codex

Nguồn thứ nhất của `roy list` là [`claude agents --json --all`](https://code.claude.com/docs/en/agent-view#list-sessions-as-json). `--all` thêm phiên nền đã kết thúc chứ không đảm bảo liệt kê mọi hội thoại từng tồn tại. `id` là mã ngắn của phiên nền; `sessionId` là UUID hội thoại. Khi trạng thái công việc là **blocked**, ưu tiên báo cần phản hồi kể cả lúc tiến trình **idle**. Tiếp đến là **waiting**, trạng thái công việc, rồi mới tới **busy/idle**. Một tiến trình còn sống có thể đã xong lượt cuối.

Khi Roy mở Claude mới, Roy cấp một UUID ngẫu nhiên bằng [--session-id](https://code.claude.com/docs/en/cli-reference). Danh sách chỉ kết hợp dữ liệu theo mã hội thoại, mã nối hoặc PID tiến trình Claude trực tiếp; không suy ra danh tính từ tên dự án. Nếu đổi hội thoại trong CLI, PID trực tiếp có thể giúp nhận ra thay đổi khi Hub làm mới. Trình bọc khởi tạo tiến trình con khác có thể không khớp. Roy không cài hook và không theo dõi hoạt động bên ngoài khi Hub đóng.

Nguồn thứ hai là **tên tệp** dạng `<UUID>.jsonl` trong thư mục dự án của [Claude Code](https://code.claude.com/docs/en/sessions#where-transcripts-are-stored). Tệp đã bị dọn, phiên không lưu, cấu hình ở tài khoản khác hoặc thư mục không đọc được có thể không xuất hiện. Roy không giải mã đường dẫn dự án từ tên thư mục. Chỉ `bind` sau khi bạn biết UUID thuộc dự án nào.

Khi thiếu CLI, quá thời gian chờ, dữ liệu không hợp lệ hoặc ID bị trùng, hãy xem thông báo từ `roy list` trước khi tiếp tục. Roy không mở phiên Claude nếu không xác nhận được hành động tương ứng. [Codex resume](https://developers.openai.com/codex/cli/reference/) được gọi theo UUID bạn nhập, không dựa vào danh sách Claude. Các CLI vẫn áp dụng đăng nhập, quyền và chi phí riêng.

## Windows không cần WSL

Chạy bản Windows x64 trong terminal có ConPTY và hỗ trợ VT. Dùng PowerShell hoặc CMD để thử lệnh. Máy Windows không tự có kernel Linux. Không hứa các tổ hợp phím, bộ gõ, clipboard ảnh và chuột hoạt động như trên Linux; ngay cả [Herdr trên Windows](https://herdr.dev/tui/docs/windows-beta/) cũng tách riêng những khác biệt này.

Nếu `roy doctor` không thấy agent đã cài qua npm:

1. Ưu tiên chỉ định `ROY_CLAUDE_BIN` hoặc `ROY_CODEX_BIN` là đường dẫn tuyệt đối tới **EXE thật** mà bạn tin cậy. Không trỏ đến `.cmd`, `.ps1` hoặc một chuỗi lệnh.
2. Nếu chỉ có bản JS, không đặt biến EXE của agent đó. Đặt `ROY_NODE_BIN` thành đường dẫn đầy đủ tới tệp `node.exe` tin cậy. Ví dụ nếu đã xác nhận đúng vị trí: `$env:ROY_NODE_BIN = 'C:\Program Files\nodejs\node.exe'`.
3. Roy chỉ thử hai tệp dưới các thư mục cục bộ có trong PATH: `node_modules\@anthropic-ai\claude-code\cli.js` và `node_modules\@openai\codex\bin\codex.js`. Nếu gói có cấu trúc khác, cách này không áp dụng. Kiểm tra PATH trước khi dùng và không thêm thư mục không tin cậy.
4. Chạy lại `roy doctor` từ terminal mới. Daemon đang giữ ô vẫn dùng môi trường lúc khởi động; chỉ dừng khi đã lưu công việc.

## Quyền truy cập và dữ liệu cục bộ

- Tiến trình nền giữ PTY. Client và daemon xác thực hai chiều bằng HMAC trên TCP loopback. Đây không phải dịch vụ mạng mã hóa cho nhiều người dùng. Không chạy với quyền Administrator hoặc root để mở phiên thường.
- **Windows dựa vào ACL riêng của hồ sơ người dùng** để bảo vệ `%USERPROFILE%\.roy-terminal\native\endpoint.json`. Tệp này chứa khóa điều khiển daemon, **không phải** mã xem dashboard. Không chia sẻ, đưa lên Git hoặc đồng bộ lên nơi dùng chung. Linux yêu cầu `~/.roy-terminal/native` thuộc người dùng hiện tại và không cấp quyền cho nhóm hoặc người khác.
- Trong thư mục `.roy-terminal`, `projects.json` có đường dẫn và liên kết UUID; `native/layout.json` chỉ có bố cục. Mã dashboard không được truyền cho chương trình mới trong ô qua `ROY_API_TOKEN`. Các ứng dụng, shell và CLI vẫn có thể tự ghi lịch sử riêng.
- Dùng `roy status` thay cho `roy list` nếu chỉ cần đếm ô. Không đăng công khai danh sách dự án, UUID, ảnh terminal hay nội dung thư mục trạng thái.

## Kiểm chứng trước khi phát hành

Xem [BUILD.md](BUILD.md) để chạy lại CI tại máy và `tests/ACCEPTANCE-NATIVE.md` trong mã nguồn hoặc gói thử để nghiệm thu. Phân biệt **đã có bài kiểm thử** với **đã có kết quả đạt trên đúng bản build**:

1. Workflow có job Linux và Windows x64: kiểm tra phụ thuộc, Go vet/test, tiến trình con thật trong PTY, build và smoke CLI/API với thư mục người dùng tạm. Bước đóng gói còn chạy bản vừa giải nén trong PTY/ConPTY và kiểm tra ô qua API sau khi tách giao diện. Linux có thêm kịch bản TUI, tách/nối và khôi phục. Không suy ra trạng thái CI từ việc thấy tệp workflow hoặc tệp EXE.
2. Trên Windows không WSL, phải kiểm tra PowerShell, CMD, đường dẫn có dấu và khoảng trắng, Telex, Ctrl+C, paste dài, resize, đóng cửa sổ rồi nối lại. Xác nhận **PID và biến shell giữ nguyên** khi chỉ tách. Sau khi khởi động lại, chỉ kỳ vọng bố cục đã lưu và shell mới.
3. Với CLI thật đã đăng nhập, kiểm tra hai phiên cùng dự án, CLI khác dự án, mất nguồn live và trùng ID. Đảm bảo phím chỉ tới ô đang chọn. Dashboard không được hiển thị lệnh hay đường dẫn.
4. Không coi kết quả đo shell giả hoặc bản Windows biên dịch chéo là bằng chứng Roy nhanh hơn Herdr, đã chạy trên Windows thật hoặc đã kiểm tra agent có đăng nhập.
