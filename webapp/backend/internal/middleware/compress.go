package middleware

import (
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"sync"
)

// gzip 書き込みラッパー
type gzipResponseWriter struct {
	io.Writer
	http.ResponseWriter
}

func (w gzipResponseWriter) Write(b []byte) (int, error) {
	return w.Writer.Write(b)
}

// gzip writer のプール（再利用でメモリ割当削減）
var gzipPool = sync.Pool{
	New: func() interface{} {
		return gzip.NewWriter(io.Discard)
	},
}

// CompressMiddleware は JSON レスポンスを gzip 圧縮
func CompressMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// クライアントが gzip をサポートしているか確認
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			next.ServeHTTP(w, r)
			return
		}

		// Content-Type が JSON の場合のみ圧縮（画像などは除外）
		// 実際の Content-Type は handler で設定されるため、ここでは全て圧縮を試みる
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Del("Content-Length") // 圧縮後のサイズは不明なので削除

		gz := gzipPool.Get().(*gzip.Writer)
		defer gzipPool.Put(gz)
		
		gz.Reset(w)
		defer gz.Close()

		gzw := gzipResponseWriter{Writer: gz, ResponseWriter: w}
		next.ServeHTTP(gzw, r)
	})
}
