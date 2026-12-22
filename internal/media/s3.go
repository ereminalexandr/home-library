package media

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// ErrNoObject — такого файла в хранилище нет.
var ErrNoObject = errors.New("файл не найден в хранилище")

// S3 — маленький клиент объектного хранилища с протоколом S3.
//
// Готовый SDK умеет в сто раз больше, но нам хватает четырёх запросов (PUT, GET, HEAD, DELETE),
// поэтому обходимся стандартной библиотекой. Протокол общий для всех S3-хранилищ:
// сервер можно заменить (Amazon S3, MinIO, SeaweedFS…), поменяв только адрес и ключи.
type S3 struct {
	BaseURL   string // http://storage:7070
	Bucket    string // «корзина» — верхний уровень, внутри неё лежат файлы
	Region    string // для своего сервера формальность, но участвует в подписи
	AccessKey string
	SecretKey string
	HTTP      *http.Client
}

func (s *S3) Put(ctx context.Context, key, contentType string, body []byte) error {
	resp, err := s.do(ctx, http.MethodPut, "/"+s.Bucket+"/"+key, contentType, body)
	if err != nil {
		return err
	}
	return finish(resp)
}

// Get возвращает содержимое файла; вызывающий обязан закрыть поток. Размер -1 — неизвестен.
func (s *S3) Get(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	resp, err := s.do(ctx, http.MethodGet, "/"+s.Bucket+"/"+key, "", nil)
	if err != nil {
		return nil, 0, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, 0, finish(resp)
	}
	return resp.Body, resp.ContentLength, nil
}

func (s *S3) Exists(ctx context.Context, key string) (bool, error) {
	return s.head(ctx, "/"+s.Bucket+"/"+key)
}

// Delete удаляет файл. Если его уже нет, S3 отвечает успехом — повторять безопасно.
func (s *S3) Delete(ctx context.Context, key string) error {
	resp, err := s.do(ctx, http.MethodDelete, "/"+s.Bucket+"/"+key, "", nil)
	if err != nil {
		return err
	}
	if err := finish(resp); !errors.Is(err, ErrNoObject) {
		return err
	}
	return nil
}

// Ping — доступно ли хранилище (для readinessProbe).
func (s *S3) Ping(ctx context.Context) error {
	ok, err := s.head(ctx, "/"+s.Bucket)
	if err == nil && !ok {
		err = fmt.Errorf("корзина %q не найдена", s.Bucket)
	}
	return err
}

// WaitReady ждёт, пока хранилище поднимется, и создаёт корзину, если её ещё нет.
// Та же идея, что и в platform.OpenDB: поды стартуют в произвольном порядке.
func (s *S3) WaitReady(ctx context.Context, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	for {
		err := s.ensureBucket(ctx)
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("хранилище недоступно: %w", err)
		}
		slog.Info("жду хранилище", "err", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (s *S3) ensureBucket(ctx context.Context) error {
	ok, err := s.head(ctx, "/"+s.Bucket)
	if err != nil || ok {
		return err
	}
	resp, err := s.do(ctx, http.MethodPut, "/"+s.Bucket, "", nil)
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusConflict { // успела создать другая реплика
		resp.Body.Close()
		return nil
	}
	return finish(resp)
}

func (s *S3) head(ctx context.Context, path string) (bool, error) {
	resp, err := s.do(ctx, http.MethodHead, path, "", nil)
	if err != nil {
		return false, err
	}
	err = finish(resp)
	if errors.Is(err, ErrNoObject) {
		return false, nil
	}
	return err == nil, err
}

func (s *S3) do(ctx context.Context, method, path, contentType string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(s.BaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	s.sign(req, body, time.Now())
	return s.HTTP.Do(req)
}

// finish закрывает ответ и превращает код в ошибку.
func finish(resp *http.Response) error {
	defer resp.Body.Close()
	if resp.StatusCode/100 == 2 {
		return nil
	}
	if resp.StatusCode == http.StatusNotFound {
		return ErrNoObject
	}
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
	return fmt.Errorf("хранилище ответило %d: %s", resp.StatusCode, msg)
}

// sign подписывает запрос по схеме AWS Signature V4.
//
// Секретный ключ по сети не передаётся: из него и текста запроса считается подпись,
// сервер считает такую же и сравнивает. В подпись входит время, поэтому перехваченный
// запрос быстро устаревает (и поэтому же часы на узлах должны идти верно).
func (s *S3) sign(req *http.Request, body []byte, now time.Time) {
	now = now.UTC()
	stamp, day := now.Format("20060102T150405Z"), now.Format("20060102")
	bodyHash := sha256Hex(body)
	req.Header.Set("X-Amz-Date", stamp)
	req.Header.Set("X-Amz-Content-Sha256", bodyHash)

	const signed = "host;x-amz-content-sha256;x-amz-date"
	canonical := strings.Join([]string{
		req.Method,
		req.URL.EscapedPath(),
		req.URL.Query().Encode(),
		"host:" + req.URL.Host,
		"x-amz-content-sha256:" + bodyHash,
		"x-amz-date:" + stamp,
		"",
		signed,
		bodyHash,
	}, "\n")

	scope := day + "/" + s.Region + "/s3/aws4_request"
	toSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + sha256Hex([]byte(canonical))

	key := hmacSHA256([]byte("AWS4"+s.SecretKey), day)
	for _, part := range []string{s.Region, "s3", "aws4_request"} {
		key = hmacSHA256(key, part)
	}
	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s,SignedHeaders=%s,Signature=%s",
		s.AccessKey, scope, signed, hex.EncodeToString(hmacSHA256(key, toSign))))
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}
