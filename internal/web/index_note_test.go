package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/hakureiyuyuko/go-acs/internal/store"
)

// 首页的备注行：铅笔按钮 + 弹窗；保存后回首页（next=/），不允许开放跳转。
func TestIndexNoteEditor(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "acs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, _, err := st.UpsertDevice(&store.Device{OUI: "001122", ProductClass: "R", SerialNumber: "NOTE-1"})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err := Register(mux, st, &stubCtrl{}, Options{}); err != nil {
		t.Fatal(err)
	}

	body := doGet(t, mux, "/").Body.String()
	if !strings.Contains(body, `data-note-edit="`+strconv.FormatInt(id, 10)+`"`) {
		t.Error("首页设备行缺少备注铅笔按钮")
	}
	if !strings.Contains(body, `id="note-edit"`) || !strings.Contains(body, `id="note-form"`) {
		t.Error("首页缺少备注编辑弹窗")
	}
	if !strings.Contains(body, "添加备注") {
		t.Error("没有备注时应显示「添加备注」")
	}

	post := func(form url.Values) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/devices/"+strconv.FormatInt(id, 10)+"/note",
			strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		mux.ServeHTTP(w, req)
		return w
	}

	w := post(url.Values{"note": {"3 楼会议室"}, "next": {"/"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("应 303，得到 %d", w.Code)
	}
	loc := w.Header().Get("Location")
	if !strings.HasPrefix(loc, "/?msg=") {
		t.Errorf("从首页保存应回到首页并带提示：%q", loc)
	}
	d, err := st.GetDevice(id)
	if err != nil || d.Note != "3 楼会议室" {
		t.Errorf("备注没保存：%+v %v", d, err)
	}

	// 首页再次渲染应显示备注文字与铅笔
	body = doGet(t, mux, "/").Body.String()
	if !strings.Contains(body, "3 楼会议室") {
		t.Error("首页没显示备注文字")
	}

	// 防开放跳转：next 只认 "/"
	w = post(url.Values{"note": {"x"}, "next": {"https://evil.example/"}})
	if loc := w.Header().Get("Location"); !strings.HasPrefix(loc, "/devices/"+strconv.FormatInt(id, 10)) {
		t.Errorf("非法 next 应回到设备详情：%q", loc)
	}
}
