package media

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Пример из документации AWS («Signature Calculations: Examples», GET Bucket Lifecycle):
// если подпись сошлась с эталоном, её примет любое S3-хранилище.
func TestSignAWSExample(t *testing.T) {
	s := &S3{Region: "us-east-1", AccessKey: "AKIAIOSFODNN7EXAMPLE",
		SecretKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"}
	req, _ := http.NewRequest("GET", "https://examplebucket.s3.amazonaws.com/?lifecycle", nil)
	s.sign(req, nil, time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC))
	const want = "fea454ca298b7da1c68078a5d1bdbfbbe0d65c699e0f91ac7a200a0136783543"
	if got := req.Header.Get("Authorization"); !strings.HasSuffix(got, "Signature="+want) {
		t.Fatalf("подпись не совпала с эталоном: %s", got)
	}
}

// fakeS3 — хранилище в памяти, говорящее по протоколу S3.
func fakeS3(t *testing.T) (*S3, map[string][]byte) {
	var mu sync.Mutex
	files := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=key/") {
			w.WriteHeader(403)
			return
		}
		body, ok := files[r.URL.Path]
		switch r.Method {
		case "PUT":
			files[r.URL.Path], _ = io.ReadAll(r.Body)
		case "DELETE":
			delete(files, r.URL.Path)
			w.WriteHeader(204)
		default:
			if !ok {
				w.WriteHeader(404)
				return
			}
			w.Write(body)
		}
	}))
	t.Cleanup(srv.Close)
	return &S3{BaseURL: srv.URL, Bucket: "photos", Region: "us-east-1", AccessKey: "key", SecretKey: "secret",
		HTTP: srv.Client()}, files
}

func testImage(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	for y := range h {
		for x := range w / 2 { // левая половина красная, правая белая
			img.Set(x, y, color.RGBA{200, 0, 0, 255})
		}
	}
	return img
}

func call(h http.Handler, method, path string, body []byte) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, bytes.NewReader(body)))
	return rec
}

func TestPhotoLifecycle(t *testing.T) {
	store, files := fakeS3(t)
	if err := store.Ping(t.Context()); err == nil {
		t.Fatal("корзины ещё нет, Ping должен вернуть ошибку")
	}
	if err := store.WaitReady(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	if err := store.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	New(store).Routes(mux)

	var buf bytes.Buffer
	jpeg.Encode(&buf, testImage(3000, 4000), nil)
	rec := call(mux, "POST", "/api/media", buf.Bytes())
	if rec.Code != 201 {
		t.Fatalf("загрузка: %d %s", rec.Code, rec.Body)
	}
	var up uploaded
	json.Unmarshal(rec.Body.Bytes(), &up)

	for path, want := range map[string]image.Point{
		"/api/media/" + up.ID:            {1200, 1600},
		"/api/media/" + up.ID + "/thumb": {360, 480},
	} {
		rec := call(mux, "GET", path, nil)
		img, err := jpeg.Decode(rec.Body)
		if err != nil {
			t.Fatalf("%s: %d %v", path, rec.Code, err)
		}
		if img.Bounds().Size() != want {
			t.Errorf("%s: размер %v, ждали %v", path, img.Bounds().Size(), want)
		}
		// Картинка не перепутана при уменьшении: слева красное, справа белое.
		r1, g1, _, _ := img.At(want.X/4, want.Y/2).RGBA()
		_, g2, _, _ := img.At(want.X*3/4, want.Y/2).RGBA()
		if r1>>8 < 180 || g1>>8 > 30 || g2>>8 < 240 {
			t.Errorf("%s: неверные цвета", path)
		}
		if !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
			t.Errorf("%s: нет кэширования", path)
		}
	}

	if rec := call(mux, "GET", "/internal/media/"+up.ID, nil); rec.Code != 204 {
		t.Errorf("exists: %d", rec.Code)
	}
	for range 2 { // повторное удаление — не ошибка
		if rec := call(mux, "DELETE", "/internal/media/"+up.ID, nil); rec.Code != 204 {
			t.Errorf("удаление: %d", rec.Code)
		}
	}
	for _, path := range []string{"/internal/media/" + up.ID, "/api/media/" + up.ID, "/api/media/не-uuid"} {
		if rec := call(mux, "GET", path, nil); rec.Code != 404 {
			t.Errorf("%s после удаления: %d", path, rec.Code)
		}
	}
	if len(files) != 1 { // осталась только запись о корзине
		t.Errorf("в хранилище остались файлы: %d", len(files))
	}
}

func TestUploadRejects(t *testing.T) {
	store, files := fakeS3(t)
	mux := http.NewServeMux()
	New(store).Routes(mux)

	var huge bytes.Buffer // весит мало, но 25 Мп в памяти
	png.Encode(&huge, image.NewGray(image.Rect(0, 0, 5000, 5000)))
	var ok bytes.Buffer
	jpeg.Encode(&ok, testImage(200, 200), nil)

	for name, c := range map[string]struct {
		body []byte
		code int
	}{
		"не картинка":     {[]byte("<html>привет</html>"), 400},
		"пустое тело":     {nil, 400},
		"много пикселей":  {huge.Bytes(), 400},
		"обрезанный файл": {ok.Bytes()[:ok.Len()/2], 400},
		"больше 10 МБ":    {make([]byte, maxUpload+1), 413},
	} {
		if rec := call(mux, "POST", "/api/media", c.body); rec.Code != c.code {
			t.Errorf("%s: %d, ждали %d (%s)", name, rec.Code, c.code, rec.Body)
		}
	}
	if len(files) != 0 {
		t.Error("отклонённые файлы попали в хранилище")
	}
}

func TestStorageDown(t *testing.T) {
	store, _ := fakeS3(t)
	store.AccessKey = "чужой" // хранилище ответит 403
	mux := http.NewServeMux()
	New(store).Routes(mux)
	if rec := call(mux, "GET", "/api/media/"+newID(), nil); rec.Code != 502 {
		t.Errorf("код %d, ждали 502", rec.Code)
	}
}
