package main

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// ======================================================= DEMO XỬ LÝ THÔNG TIN
// Mỗi mục demo đi theo 5 bước:
//   B1 bài toán → B2 câu SQL → B3 bảng liên quan (trước) → B4 thực thi → B5 bảng liên quan (sau) / output.
//
// File này chỉ giữ đề bài và câu truy vấn. Mã nguồn procedure / trigger / function, dữ liệu các bảng
// và cả tham số (mã thiết bị, mã nhân viên…) đều đọc trực tiếp từ MySQL mỗi lần mở trang.

// demoTable là một bảng liên quan cần xem trước và sau khi chạy.
type demoTable struct {
	Ten string // tên bảng hiện trên màn hình
	SQL string
}

// demoMuc là một mục demo. Trong SQL, {Ten} được thay bằng cột Ten của câu ThamSo.
type demoMuc struct {
	Key, Nhom, DoiTuong string
	BaiToan             string
	ThamSo              string // SELECT trả về 1 dòng tham số lấy từ dữ liệu hiện có
	ChuanBi             string // câu chạy trước câu chính (rỗng = không có)
	SQL                 string
	Bang                []demoTable
	ChinhYeu            string // regexp các dòng cần chú ý trong mã nguồn
}

const (
	nhomSP  = "Stored procedure"
	nhomTRG = "Trigger"
	nhomFN  = "Function"
	nhomCUR = "Cursor"
)

const xemTB = "SELECT MaTB, TenTB, MaPB, TinhTrang FROM THIETBI WHERE MaTB = '{MaTB}'"
const xemPhieu = "SELECT MaPhieu, MaTB, MaNV, NgayCap, NgayThuHoi, TinhTrangKhiThuHoi FROM PHIEUCAPPHAT ORDER BY MaPhieu DESC LIMIT 3"
const xemNhatKy = "SELECT MaNK, HanhDong, GiaTriCu, GiaTriMoi FROM NHATKY_THIETBI WHERE MaTB = '{MaTB}' ORDER BY MaNK DESC LIMIT 3"

const maTBMoi = "CONCAT('TB', LPAD((SELECT MAX(CAST(SUBSTRING(MaTB, 3) AS UNSIGNED)) + 1 FROM THIETBI), 3, '0')) AS MaTB"
const maPhieuMoi = "(SELECT CONCAT('PCP', LPAD(MAX(CAST(SUBSTRING(MaPhieu, 4) AS UNSIGNED)) + 1, 3, '0')) FROM PHIEUCAPPHAT) AS MaPhieu"

var demoList = []demoMuc{
	// ---------- 5 stored procedure ----------
	{Key: "sp1", Nhom: nhomSP, DoiTuong: "sp_ThemThietBi",
		BaiToan:  "Phòng IT vừa mua một laptop. Xây dựng procedure thêm thiết bị vào kho, báo lỗi nếu mã thiết bị đã tồn tại.",
		ThamSo:   "SELECT " + maTBMoi,
		SQL:      "CALL sp_ThemThietBi('{MaTB}', 'Dell Latitude 5440', 'DL5440-{MaTB}', 'LTB02', 'PB02', CURDATE(), 23500000, NULL);",
		Bang:     []demoTable{{"THIETBI (3 dòng cuối)", "SELECT MaTB, TenTB, MaPB, GiaTri, TinhTrang FROM THIETBI ORDER BY MaTB DESC LIMIT 3"}},
		ChinhYeu: `IF EXISTS|SIGNAL|INSERT INTO|VALUES`},
	{Key: "sp2", Nhom: nhomSP, DoiTuong: "sp_CapPhatThietBi",
		BaiToan: "Giao một thiết bị đang rảnh cho nhân viên. Xây dựng procedure tự sinh mã phiếu, lập phiếu cấp phát và ROLLBACK nếu có lỗi.",
		ThamSo:  "SELECT MaTB FROM THIETBI WHERE TinhTrang = 'Sẵn sàng' ORDER BY MaTB DESC LIMIT 1",
		SQL:     "CALL sp_CapPhatThietBi('{MaTB}', 'NV020', 'NV012', 'Cấp máy mới', @MaPhieu);",
		Bang:    []demoTable{{"PHIEUCAPPHAT (3 phiếu cuối)", xemPhieu}, {"THIETBI", xemTB}}, ChinhYeu: `ROLLBACK|START TRANSACTION|LPAD|INSERT INTO|COMMIT`},
	{Key: "sp3", Nhom: nhomSP, DoiTuong: "sp_ThuHoiThietBi",
		BaiToan: "Nhân viên trả máy. Xây dựng procedure tìm phiếu đang hiệu lực của thiết bị, ghi ngày thu hồi và tình trạng máy lúc trả.",
		ThamSo:  "SELECT MaTB FROM PHIEUCAPPHAT WHERE NgayThuHoi IS NULL ORDER BY MaPhieu DESC LIMIT 1",
		SQL:     "CALL sp_ThuHoiThietBi('{MaTB}', 'Tốt', 'Trả máy');",
		Bang:    []demoTable{{"PHIEUCAPPHAT", "SELECT MaPhieu, MaTB, MaNV, NgayCap, NgayThuHoi, TinhTrangKhiThuHoi FROM PHIEUCAPPHAT WHERE MaTB = '{MaTB}' ORDER BY MaPhieu DESC LIMIT 2"}, {"THIETBI", xemTB}}, ChinhYeu: `NgayThuHoi IS NULL|SIGNAL|UPDATE PHIEUCAPPHAT|SET NgayThuHoi|TinhTrangKhiThuHoi =`},
	{Key: "sp4", Nhom: nhomSP, DoiTuong: "sp_DieuChuyenThietBi",
		BaiToan: "Chuyển một thiết bị sang phòng Pháp chế. Xây dựng procedure điều chuyển, không cho chuyển thiết bị đang có người dùng.",
		ThamSo:  "SELECT MaTB FROM THIETBI WHERE TinhTrang = 'Sẵn sàng' AND MaPB <> 'PB10' ORDER BY MaTB DESC LIMIT 1",
		SQL:     "CALL sp_DieuChuyenThietBi('{MaTB}', 'PB10');",
		Bang:    []demoTable{{"THIETBI", xemTB}, {"NHATKY_THIETBI", xemNhatKy}}, ChinhYeu: `IN \('Đang sử dụng'|không thể điều chuyển|UPDATE THIETBI`},
	{Key: "sp5", Nhom: nhomSP, DoiTuong: "sp_GhiNhanBaoTri",
		BaiToan: "Máy chiếu bị mờ, cần gửi sửa. Xây dựng procedure lập phiếu bảo trì, chỉ nhận thiết bị không có người đang dùng.",
		ThamSo:  "SELECT MaTB FROM THIETBI WHERE TinhTrang IN ('Sẵn sàng', 'Hỏng') ORDER BY MaLoai = 'LTB07' DESC, MaTB LIMIT 1",
		SQL:     "CALL sp_GhiNhanBaoTri('{MaTB}', 'Máy chiếu bị mờ', 'Epson Việt Nam');",
		Bang:    []demoTable{{"BAOTRI (3 dòng cuối)", "SELECT MaBT, MaTB, NgayBatDau, NoiDung, TrangThai FROM BAOTRI ORDER BY MaBT DESC LIMIT 3"}, {"THIETBI", xemTB}}, ChinhYeu: `Cần thu hồi|LPAD|INSERT INTO|VALUES`},

	// ---------- 5 trigger ----------
	{Key: "tr1", Nhom: nhomTRG, DoiTuong: "trg_ThietBi_BI",
		BaiToan:  "Xây dựng trigger chặn thêm thiết bị có ngày mua lớn hơn ngày hiện tại.",
		ThamSo:   "SELECT " + maTBMoi,
		SQL:      "INSERT INTO THIETBI(MaTB, TenTB, MaLoai, MaPB, NgayMua, GiaTri)\nVALUES ('{MaTB}', 'Laptop thử', 'LTB02', 'PB02', CURDATE() + INTERVAL 5 DAY, 20000000);",
		Bang:     []demoTable{{"THIETBI (3 dòng cuối)", "SELECT MaTB, TenTB, NgayMua, TinhTrang FROM THIETBI ORDER BY MaTB DESC LIMIT 3"}},
		ChinhYeu: `BEFORE INSERT|NEW\.NgayMua > CURDATE|Ngày mua không được`},
	{Key: "tr2", Nhom: nhomTRG, DoiTuong: "trg_CapPhat_BI",
		BaiToan:  "Xây dựng trigger chặn cấp phát thiết bị đang có người dùng hoặc cấp cho nhân viên đã nghỉ việc.",
		ThamSo:   "SELECT MaTB, " + maPhieuMoi + " FROM THIETBI WHERE TinhTrang = 'Đang sử dụng' ORDER BY MaTB LIMIT 1",
		SQL:      "INSERT INTO PHIEUCAPPHAT(MaPhieu, MaTB, MaNV, NguoiCap, NgayCap)\nVALUES ('{MaPhieu}', '{MaTB}', 'NV020', 'NV012', CURDATE());",
		Bang:     []demoTable{{"THIETBI", xemTB}, {"PHIEUCAPPHAT (3 phiếu cuối)", xemPhieu}},
		ChinhYeu: `BEFORE INSERT|<> 'Sẵn sàng'|Không thể cấp phát|<> 'Đang làm'|đã nghỉ việc`},
	{Key: "tr3", Nhom: nhomTRG, DoiTuong: "trg_CapPhat_AI",
		BaiToan:  "Xây dựng trigger tự chuyển thiết bị sang “Đang sử dụng” ngay khi có phiếu cấp phát mới.",
		ThamSo:   "SELECT MaTB, " + maPhieuMoi + " FROM THIETBI WHERE TinhTrang = 'Sẵn sàng' ORDER BY MaTB DESC LIMIT 1",
		SQL:      "INSERT INTO PHIEUCAPPHAT(MaPhieu, MaTB, MaNV, NguoiCap, NgayCap)\nVALUES ('{MaPhieu}', '{MaTB}', 'NV014', 'NV012', CURDATE());",
		Bang:     []demoTable{{"THIETBI", xemTB}, {"PHIEUCAPPHAT (3 phiếu cuối)", xemPhieu}},
		ChinhYeu: `AFTER INSERT|UPDATE THIETBI`},
	{Key: "tr4", Nhom: nhomTRG, DoiTuong: "trg_CapPhat_AU",
		BaiToan:  "Xây dựng trigger cập nhật thiết bị khi thu hồi: trả máy tốt thì “Sẵn sàng”, trả máy hỏng thì “Hỏng”.",
		ThamSo:   "SELECT MaTB, MaPhieu FROM PHIEUCAPPHAT WHERE NgayThuHoi IS NULL ORDER BY MaPhieu DESC LIMIT 1",
		SQL:      "UPDATE PHIEUCAPPHAT\nSET NgayThuHoi = CURDATE(), TinhTrangKhiThuHoi = 'Hỏng'\nWHERE MaPhieu = '{MaPhieu}';",
		Bang:     []demoTable{{"THIETBI", xemTB}, {"PHIEUCAPPHAT", "SELECT MaPhieu, MaTB, MaNV, NgayCap, NgayThuHoi, TinhTrangKhiThuHoi FROM PHIEUCAPPHAT WHERE MaPhieu = '{MaPhieu}'"}},
		ChinhYeu: `AFTER UPDATE|IS NOT NULL|IF\(NEW`},
	{Key: "tr5", Nhom: nhomTRG, DoiTuong: "trg_ThietBi_AU",
		BaiToan:  "Xây dựng trigger tự ghi nhật ký mỗi khi thiết bị đổi tình trạng hoặc đổi phòng ban.",
		ThamSo:   "SELECT MaTB FROM THIETBI WHERE TinhTrang = 'Hỏng' ORDER BY MaTB DESC LIMIT 1",
		SQL:      "UPDATE THIETBI SET TinhTrang = 'Sẵn sàng'\nWHERE MaTB = '{MaTB}';",
		Bang:     []demoTable{{"NHATKY_THIETBI", "SELECT MaNK, MaTB, HanhDong, GiaTriCu, GiaTriMoi, ThoiGian FROM NHATKY_THIETBI ORDER BY MaNK DESC LIMIT 4"}, {"THIETBI", xemTB}},
		ChinhYeu: `AFTER UPDATE|OLD\.\w+ <> NEW|INSERT INTO|VALUES`},

	// ---------- 3 function ----------
	{Key: "fn1", Nhom: nhomFN, DoiTuong: "fn_GiaTriConLai",
		BaiToan:  "Xây dựng function tính giá trị còn lại của một thiết bị, khấu hao đều trong 5 năm.",
		SQL:      "SELECT MaTB, TenTB, NgayMua, GiaTri, fn_GiaTriConLai(MaTB) AS GiaTriConLai\nFROM THIETBI WHERE MaPB = 'PB06';",
		Bang:     []demoTable{{"THIETBI của phòng Công nghệ thông tin", "SELECT MaTB, TenTB, NgayMua, GiaTri FROM THIETBI WHERE MaPB = 'PB06' ORDER BY MaTB"}},
		ChinhYeu: `TIMESTAMPDIFF|RETURN ROUND`},
	{Key: "fn2", Nhom: nhomFN, DoiTuong: "fn_TongGiaTriPhongBan",
		BaiToan:  "Xây dựng function tính tổng giá trị thiết bị một phòng ban đang quản lý, không tính máy đã thanh lý.",
		SQL:      "SELECT MaPB, TenPB, fn_TongGiaTriPhongBan(MaPB) AS TongGiaTri\nFROM PHONGBAN WHERE MaPB IN ('PB02', 'PB03');",
		Bang:     []demoTable{{"THIETBI của hai phòng PB02, PB03", "SELECT MaPB, MaTB, TenTB, GiaTri, TinhTrang FROM THIETBI WHERE MaPB IN ('PB02', 'PB03') ORDER BY MaPB, MaTB"}},
		ChinhYeu: `SUM\(GiaTri\)|<> 'Thanh lý'`},
	{Key: "fn3", Nhom: nhomFN, DoiTuong: "fn_SoThietBiDangGiu",
		BaiToan:  "Xây dựng function đếm số thiết bị một nhân viên đang giữ, để biết cần thu hồi bao nhiêu máy khi họ nghỉ.",
		SQL:      "SELECT MaNV, HoTen, fn_SoThietBiDangGiu(MaNV) AS SoThietBi\nFROM NHANVIEN WHERE MaPB IN ('PB04', 'PB08');",
		Bang:     []demoTable{{"PHIEUCAPPHAT chưa thu hồi của PB04, PB08", "SELECT p.MaPhieu, p.MaTB, p.MaNV, nv.HoTen, p.NgayThuHoi FROM PHIEUCAPPHAT p JOIN NHANVIEN nv ON nv.MaNV = p.MaNV WHERE p.NgayThuHoi IS NULL AND nv.MaPB IN ('PB04', 'PB08') ORDER BY p.MaNV"}},
		ChinhYeu: `COUNT|NgayThuHoi IS NULL`},

	// ---------- 2 cursor ----------
	{Key: "cu1", Nhom: nhomCUR, DoiTuong: "sp_ThuHoiTheoNhanVienNghiViec",
		BaiToan: "Một nhân viên nghỉ việc khi còn giữ nhiều máy. Dùng cursor duyệt từng phiếu chưa trả của người nghỉ việc và thu hồi tự động.",
		ThamSo: "SELECT p.MaNV FROM PHIEUCAPPHAT p JOIN NHANVIEN nv ON nv.MaNV = p.MaNV " +
			"WHERE p.NgayThuHoi IS NULL AND nv.TrangThai = 'Đang làm' AND nv.MaNV NOT IN (SELECT MaNV FROM TAIKHOAN) " +
			"GROUP BY p.MaNV ORDER BY COUNT(*) DESC, p.MaNV DESC LIMIT 1",
		ChuanBi: "UPDATE NHANVIEN SET TrangThai = 'Nghỉ việc' WHERE MaNV = '{MaNV}';",
		SQL:     "CALL sp_ThuHoiTheoNhanVienNghiViec();",
		Bang: []demoTable{{"PHIEUCAPPHAT", "SELECT MaPhieu, MaTB, MaNV, NgayCap, NgayThuHoi FROM PHIEUCAPPHAT WHERE MaNV = '{MaNV}' ORDER BY MaPhieu"},
			{"THIETBI", "SELECT DISTINCT tb.MaTB, tb.TenTB, tb.TinhTrang FROM THIETBI tb JOIN PHIEUCAPPHAT p ON p.MaTB = tb.MaTB WHERE p.MaNV = '{MaNV}' ORDER BY tb.MaTB"}},
		ChinhYeu: `CURSOR FOR|OPEN|FETCH|LEAVE|UPDATE PHIEUCAPPHAT|CLOSE`},
	{Key: "cu2", Nhom: nhomCUR, DoiTuong: "sp_KiemKeTheoPhongBan",
		BaiToan:  "Cuối kỳ cần kiểm kê tài sản. Dùng cursor duyệt từng phòng ban, đếm thiết bị và cộng giá trị còn lại của mỗi phòng.",
		SQL:      "CALL sp_KiemKeTheoPhongBan();",
		Bang:     []demoTable{{"PHONGBAN", "SELECT pb.MaPB, pb.TenPB, COUNT(tb.MaTB) AS SoThietBi FROM PHONGBAN pb LEFT JOIN THIETBI tb ON tb.MaPB = pb.MaPB GROUP BY pb.MaPB, pb.TenPB ORDER BY pb.MaPB"}},
		ChinhYeu: `CURSOR FOR|OPEN|FETCH|LEAVE|INSERT INTO tmp|CLOSE`},
}

func findDemo(key string) int {
	for i, d := range demoList {
		if d.Key == key {
			return i
		}
	}
	return 0
}

// demoBang là dữ liệu một bảng để in ra; o[dòng][cột] = true nếu ô đó mới hoặc đã đổi.
type demoBang struct {
	Ten  string
	Cols []string
	Rows []demoDong
}
type demoDong struct {
	Moi bool
	O   []demoO
}
type demoO struct {
	Cot, Gia string
	Doi      bool
}

// demoKetQua giữ lại kết quả lần thực thi gần nhất của một mục trong phiên.
type demoKetQua struct {
	Key                string
	Luc, Ms, Loi       string
	SQL, ChuanBi       string
	Truoc, Sau         []demoBang
	Output             *demoBang
	SoDongBiAnhHuong   int64
	KhongDoi, CoDuLieu bool
}

var reThamSo = regexp.MustCompile(`\{(\w+)\}`)
var reGiaTri = regexp.MustCompile(`^[\p{L}\p{N}_\- ]{1,40}$`)

// dienThamSo thay {Ten} bằng giá trị đọc từ MySQL. Chỉ nhận chữ, số, gạch nối để câu SQL luôn an toàn.
func dienThamSo(q string, p map[string]string) string {
	return reThamSo.ReplaceAllStringFunc(q, func(m string) string {
		if v := p[m[1:len(m)-1]]; reGiaTri.MatchString(v) {
			return v
		}
		return ""
	})
}

func (d demoMuc) thamSo(db *DB) (map[string]string, error) {
	if d.ThamSo == "" {
		return map[string]string{}, nil
	}
	p, err := queryOne(db, d.ThamSo)
	if err == nil && len(p) == 0 {
		err = fmt.Errorf("không còn dữ liệu phù hợp cho mục này, hãy nạp lại dữ liệu mẫu")
	}
	return p, err
}

func (d demoMuc) docBang(db *DB, p map[string]string) ([]demoBang, error) {
	var out []demoBang
	for _, b := range d.Bang {
		t, err := queryTable(db, dienThamSo(b.SQL, p))
		if err != nil {
			return out, err
		}
		out = append(out, toBang(b.Ten, t, nil))
	}
	return out, nil
}

// toBang đổi Table thành bảng để in; nếu có bảng trước thì đánh dấu dòng mới và ô đã đổi.
func toBang(ten string, t *Table, truoc *demoBang) demoBang {
	b := demoBang{Ten: ten, Cols: t.Cols}
	cu := map[string]demoDong{}
	if truoc != nil {
		for _, r := range truoc.Rows {
			if len(r.O) > 0 {
				cu[r.O[0].Gia] = r
			}
		}
	}
	for _, r := range t.Rows {
		d := demoDong{}
		var c0 demoDong
		coCu := false
		if len(t.Cols) > 0 {
			c0, coCu = cu[r[t.Cols[0]]]
		}
		d.Moi = truoc != nil && !coCu
		for i, c := range t.Cols {
			doi := coCu && i < len(c0.O) && c0.O[i].Gia != r[c]
			d.O = append(d.O, demoO{Cot: c, Gia: r[c], Doi: doi})
		}
		b.Rows = append(b.Rows, d)
	}
	return b
}

var reTrigDau = regexp.MustCompile(`(?s)^(CREATE TRIGGER \S+) (BEFORE|AFTER) (\w+) ON (\S+) FOR EACH ROW BEGIN`)

// maNguon đọc mã nguồn đối tượng đang cài trong MySQL (SHOW CREATE …).
// Đọc nội dung procedure / function cần quyền SHOW_ROUTINE hoặc là người tạo, nên ưu tiên kết nối quản trị.
func (a *App) maNguon(ctx context.Context, d demoMuc, s *Session) (string, error) {
	loai, cot := "PROCEDURE", "Create Procedure"
	switch d.Nhom {
	case nhomTRG:
		loai, cot = "TRIGGER", "SQL Original Statement"
	case nhomFN:
		loai, cot = "FUNCTION", "Create Function"
	}
	pool := a.pools.Role[s.Role]
	if adm, err := a.openAdmin(); err == nil {
		defer adm.Close()
		pool = adm
	}
	c, err := pool.Conn(ctx)
	if err != nil {
		return "", err
	}
	defer c.Close()
	src, err := showCreate(ctx, c, loai, d.DoiTuong, cot)
	if err != nil {
		return "", fmt.Errorf("%w. User MySQL cần quyền SHOW_ROUTINE", err)
	}
	src = strings.NewReplacer("`", "", "\r", "").Replace(src)
	src = strings.Replace(src, ") RETURNS ", ")\nRETURNS ", 1)
	return reTrigDau.ReplaceAllString(src, "$1\n$2 $3 ON $4\nFOR EACH ROW\nBEGIN"), nil
}

type demoLine struct {
	So   int
	Chu  template.HTML
	Chot bool
}

var reSQLTok = regexp.MustCompile(`(--[^\n]*)|('(?:[^']|'')*')|\b((?:sp|fn|vw|trg)_\w+)|\b(CREATE|PROCEDURE|TRIGGER|FUNCTION|BEFORE|AFTER|FOR|EACH|ROW|BEGIN|END|DECLARE|DEFAULT|IF|THEN|ELSE|EXISTS|NOT|NULL|IS|SELECT|FROM|WHERE|INSERT|INTO|VALUES|UPDATE|SET|DELETE|SIGNAL|SQLSTATE|MESSAGE_TEXT|RETURN|RETURNS|READS|SQL|DATA|CURSOR|OPEN|FETCH|CLOSE|LOOP|LEAVE|CONTINUE|EXIT|HANDLER|FOUND|SQLEXCEPTION|START|TRANSACTION|COMMIT|ROLLBACK|RESIGNAL|CALL|IN|OUT|AS|AND|OR|ON|JOIN|LEFT|ORDER|GROUP|BY|DESC|LIMIT|TEMPORARY|TABLE|DROP|PRIMARY|KEY|CURDATE|INTERVAL|DAY)\b`)

// toMau tô màu một đoạn SQL.
func toMau(s string) template.HTML {
	var b strings.Builder
	last := 0
	for _, m := range reSQLTok.FindAllStringSubmatchIndex(s, -1) {
		b.WriteString(template.HTMLEscapeString(s[last:m[0]]))
		cls := "k"
		switch {
		case m[2] >= 0:
			cls = "c"
		case m[4] >= 0:
			cls = "s"
		case m[6] >= 0:
			cls = "o"
		}
		b.WriteString(`<span class="` + cls + `">` + template.HTMLEscapeString(s[m[0]:m[1]]) + `</span>`)
		last = m[1]
	}
	b.WriteString(template.HTMLEscapeString(s[last:]))
	return template.HTML(b.String())
}

func (d demoMuc) dongMa(src string) []demoLine {
	re := regexp.MustCompile(d.ChinhYeu)
	var out []demoLine
	for i, l := range strings.Split(strings.TrimSpace(src), "\n") {
		l = strings.TrimRight(l, " ")
		out = append(out, demoLine{i + 1, toMau(l), d.ChinhYeu != "" && re.MatchString(l)})
	}
	return out
}

type demoNhom struct {
	Ten string
	Muc []demoTab
}
type demoTab struct {
	Key, Ten string
	So       int
	On       bool
}

// demoSQL: màn hình demo. GET hiện B1–B3 (và B5 nếu vừa chạy); POST là B4, thực thi rồi quay lại.
func (a *App) demoSQL(w http.ResponseWriter, r *http.Request, s *Session) {
	db := a.db(s)
	if r.Method == http.MethodPost {
		a.demoChay(w, r, s, db)
		return
	}
	i := findDemo(r.URL.Query().Get("muc"))
	d := demoList[i]
	data := map[string]any{"D": d, "I": i + 1, "N": len(demoList)}

	var nhom []demoNhom
	for k, m := range demoList {
		if len(nhom) == 0 || nhom[len(nhom)-1].Ten != m.Nhom {
			nhom = append(nhom, demoNhom{Ten: m.Nhom})
		}
		g := &nhom[len(nhom)-1]
		g.Muc = append(g.Muc, demoTab{m.Key, m.DoiTuong, len(g.Muc) + 1, k == i})
	}
	data["Nhom"] = nhom
	if i+1 < len(demoList) {
		data["Tiep"] = demoList[i+1].Key
	}

	src, err := a.maNguon(r.Context(), d, s)
	if err != nil {
		data["LoadErr"] = friendlyError(err)
	}
	data["Ma"] = d.dongMa(src)

	a.mu.Lock()
	kq := s.Demo
	if r.URL.Query().Get("xong") == "" || kq == nil || kq.Key != d.Key {
		kq = nil
	}
	a.mu.Unlock()
	if kq != nil {
		data["KQ"], data["Truoc"] = kq, kq.Truoc
		data["SQL"], data["ChuanBi"] = toMau(kq.SQL), toMau(kq.ChuanBi)
	} else {
		p, err := d.thamSo(db)
		if err == nil {
			data["Truoc"], err = d.docBang(db, p)
		}
		if err != nil {
			data["LoadErr"] = friendlyError(err)
		}
		data["SQL"], data["ChuanBi"] = toMau(dienThamSo(d.SQL, p)), toMau(dienThamSo(d.ChuanBi, p))
	}
	a.page(w, r, s, "demosql", "Demo xử lý thông tin", data)
}

// demoChay thực thi câu SQL của một mục. Trình duyệt chỉ gửi mã mục, không gửi câu SQL.
func (a *App) demoChay(w http.ResponseWriter, r *http.Request, s *Session, db *DB) {
	d := demoList[findDemo(r.FormValue("muc"))]
	to := "/demo-sql?muc=" + d.Key
	p, err := d.thamSo(db)
	if err != nil {
		a.flash(w, r, s, to, "", err)
		return
	}
	kq := &demoKetQua{Key: d.Key, SQL: dienThamSo(d.SQL, p), ChuanBi: dienThamSo(d.ChuanBi, p)}
	if kq.Truoc, err = d.docBang(db, p); err != nil {
		a.flash(w, r, s, to, "", err)
		return
	}
	start := time.Now()
	if kq.ChuanBi != "" {
		if _, err = db.Exec(kq.ChuanBi); err != nil {
			a.flash(w, r, s, to, "", err)
			return
		}
	}
	if q := strings.TrimSuffix(kq.SQL, ";"); strings.HasPrefix(q, "CALL") || strings.HasPrefix(q, "SELECT") {
		t, e := queryTable(db, q)
		if err = e; err == nil {
			b := toBang("Kết quả MySQL trả về", t, nil)
			kq.Output = &b
		}
	} else if res, e := db.Exec(q); e != nil {
		err = e
	} else {
		kq.SoDongBiAnhHuong, _ = res.RowsAffected()
	}
	kq.Ms = fmt.Sprintf("%.1f ms", float64(time.Since(start).Microseconds())/1000)
	kq.Luc = start.Format("15:04:05")
	if err != nil {
		kq.Loi = friendlyError(err)
	}
	// Function chỉ đọc dữ liệu và kiểm kê chỉ tổng hợp: output là kết quả, không cần in lại bảng.
	if d.Nhom != nhomFN && d.Key != "cu2" {
		for i, b := range d.Bang {
			t, e := queryTable(db, dienThamSo(b.SQL, p))
			if e != nil {
				a.flash(w, r, s, to, "", e)
				return
			}
			kq.Sau = append(kq.Sau, toBang(b.Ten, t, &kq.Truoc[i]))
		}
	}
	a.mu.Lock()
	s.Demo = kq
	a.mu.Unlock()
	http.Redirect(w, r, to+"&xong=1#b5", http.StatusSeeOther)
}
