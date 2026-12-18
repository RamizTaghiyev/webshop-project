package mail

import (
	"bufio"
	"context"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"testing"
	"time"
)

func TestFormat(t *testing.T) {
	m := Message{To: "buyer@example.com", Subject: "Your files — order 1", Body: "Hi,\nlink: https://shop.example/api/downloads/abc_DEF-123\n"}
	raw, err := Format("shop@example.com", m, time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if got := msg.Header.Get("To"); got != "buyer@example.com" {
		t.Errorf("To = %q", got)
	}
	subj, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || subj != m.Subject {
		t.Errorf("Subject = %q (%v)", subj, err)
	}
	if !strings.HasSuffix(msg.Header.Get("Message-ID"), "@example.com>") {
		t.Errorf("Message-ID = %q", msg.Header.Get("Message-ID"))
	}
	body, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.ReplaceAll(string(body), "\r\n", "\n"); got != m.Body {
		t.Errorf("body = %q", got)
	}

	for _, bad := range []Message{{To: "a@b.c\r\nBcc: x@y.z", Subject: "s"}, {To: "a@b.c", Subject: "s\nBcc: x@y.z"}} {
		if _, err := Format("shop@example.com", bad, time.Now()); err == nil {
			t.Errorf("header injection accepted: %+v", bad)
		}
	}
}

// TestSMTPSend talks to a minimal SMTP server on a local port.
func TestSMTPSend(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan []string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		say := func(s string) { io.WriteString(conn, s+"\r\n") }
		var lines []string
		say("220 test ESMTP")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				got <- lines
				return
			}
			line = strings.TrimRight(line, "\r\n")
			lines = append(lines, line)
			switch cmd := strings.ToUpper(line); {
			case strings.HasPrefix(cmd, "EHLO"):
				say("250 test")
			case cmd == "DATA":
				say("354 go on")
				for {
					l, err := r.ReadString('\n')
					if err != nil || l == ".\r\n" {
						break
					}
					lines = append(lines, strings.TrimRight(l, "\r\n"))
				}
				say("250 queued")
			case cmd == "QUIT":
				say("221 bye")
				got <- lines
				return
			default:
				say("250 ok")
			}
		}
	}()

	host, port, _ := net.SplitHostPort(ln.Addr().String())
	s := SMTP{Host: host, Port: port, From: "shop@example.com"}
	if err := s.Send(context.Background(), Message{To: "buyer@example.com", Subject: "Hi", Body: "hello"}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Join(<-got, "\n")
	for _, want := range []string{"MAIL FROM:<shop@example.com>", "RCPT TO:<buyer@example.com>", "To: buyer@example.com", "hello"} {
		if !strings.Contains(lines, want) {
			t.Errorf("SMTP session lacks %q:\n%s", want, lines)
		}
	}
}

func TestFake(t *testing.T) {
	f := &Fake{}
	f.SetFail(true)
	if err := f.Send(context.Background(), Message{To: "a@b.c"}); err == nil {
		t.Fatal("Fail not honoured")
	}
	f.SetFail(false)
	if err := f.Send(context.Background(), Message{To: "a@b.c"}); err != nil || len(f.Sent()) != 1 {
		t.Fatalf("sent %d, err %v", len(f.Sent()), err)
	}
}
