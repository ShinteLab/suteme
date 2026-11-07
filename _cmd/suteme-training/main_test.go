package main

import "testing"

func TestListenAddr(t *testing.T) {
	cases := []struct {
		addr, port string
		portSet    bool
		want       string
		wantErr    bool
	}{
		{"", "8080", false, ":8080", false},
		{"", "9000", true, ":9000", false},
		{"localhost", "8080", false, "localhost:8080", false},
		{"localhost", "9000", true, "localhost:9000", false},
		{"localhost:8888", "8080", false, "localhost:8888", false},
		{":8888", "8080", false, ":8888", false},
		{"127.0.0.1:8888", "8080", false, "127.0.0.1:8888", false},
		{"::1", "8080", false, "[::1]:8080", false},
		{"[::1]", "8080", false, "[::1]:8080", false},
		{"[::1]:8888", "8080", false, "[::1]:8888", false},
		{"localhost:", "8080", false, "localhost:8080", false},
		// 両方でポートを指定したら、同じ値でもエラー
		{"localhost:8888", "9000", true, "", true},
		{"localhost:8080", "8080", true, "", true},
	}
	for _, c := range cases {
		got, err := listenAddr(c.addr, c.port, c.portSet)
		if (err != nil) != c.wantErr || got != c.want {
			t.Errorf("listenAddr(%q, %q, %v) = %q, %v; want %q (err=%v)", c.addr, c.port, c.portSet, got, err, c.want, c.wantErr)
		}
	}
}
