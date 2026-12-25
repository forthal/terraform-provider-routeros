package routeros

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"os"
	"sync/atomic"
	"time"
)

// restHangLogged writes each request of REST with its times to the file in ROS_TEST_REST_LOG: for the question about
// the hang only, on the test routers of CI. Not to be merged.
func restHangLogged(next http.RoundTripper) http.RoundTripper {
	if os.Getenv("ROS_TEST_REST_LOG") == "" {
		return next
	}
	return restHangLog{next, os.Getenv("ROS_TEST_REST_LOG")}
}

const restHangUnanswered = "NO ANSWER"

var restHangCount atomic.Int64

type restHangLog struct {
	next http.RoundTripper
	file string
}

func (l restHangLog) write(format string, args ...any) {
	f, err := os.OpenFile(l.file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	_, _ = f.WriteString(time.Now().UTC().Format("15:04:05.000 ") + fmt.Sprintf(format, args...) + "\n")
}

func (l restHangLog) RoundTrip(req *http.Request) (*http.Response, error) {
	n, body := restHangCount.Add(1), []byte(nil)
	if req.Body != nil {
		body, _ = io.ReadAll(req.Body)
		_ = req.Body.Close()
		req = req.Clone(req.Context())
		req.Body = io.NopCloser(bytes.NewReader(body))
	}
	conn := "no connection"
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) {
		conn = fmt.Sprintf("port %s", i.Conn.LocalAddr())
		if i.Reused {
			conn += " again"
		}
		l.write("#%d %s", n, conn)
	}}))
	l.write("#%d > %s %s %s", n, req.Method, req.URL.RequestURI(), body)
	began := time.Now()
	late := time.AfterFunc(8*time.Second, func() { l.write("#%d %s for 8 s: %s %s", n, restHangUnanswered, req.Method, req.URL.Path) })
	res, err := l.next.RoundTrip(req)
	late.Stop()
	took := time.Since(began).Round(time.Millisecond)
	if err != nil {
		l.write("#%d < %v after %s", n, err, took)
	} else {
		l.write("#%d < %d after %s", n, res.StatusCode, took)
	}
	return res, err
}
