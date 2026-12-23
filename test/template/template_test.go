package template_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/scoutbin/digest/internal/template"
)

func TestBuild(t *testing.T) {
	testcases := []struct{ name, in, want string }{
		{"integer", "retry 3 of 5", "retry <num> of <num>"},
		{"signed decimal", "delta -1.5 and +2", "delta <num> and <num>"},
		{"hex", "addr 0xdeadbeef", "addr <num>"},
		{"unit suffix", "took 250ms, 1.5s, 12KB, 99%", "took <num>, <num>, <num>, <num>"},
		{"four-letter unit is not a number", "took 250secs", "took 250secs"},
		{"bracketed pid", "pid [4242] died", "pid [<num>] died"},
		{"version kept", "upgrade to 1.2.3", "upgrade to 1.2.3"},
		{"clock", "at 12:00:00 done", "at <num>:<num>:<num> done"},
		{"colon key", "cache miss for key sku:48213", "cache miss for key sku:<num>"},
		{"host port", "listening on host:8080", "listening on host:<num>"},
		{"ipv6 loopback bracket port", "dial [::1]:443 failed", "dial <ip> failed"},
		{"ipv6 bare", "peer 2001:db8::1 down", "peer <ip> down"},
		{"url scheme", "GET http://svc/a/42 failed", "GET http://svc/a/<num> failed"},
		{"hex id with letter suffix", "Batch 035519fc failed", "Batch <id> failed"},
		{"hex id letters first", "Batch f920da82 failed", "Batch <id> failed"},
		{"eight digits stay num", "Batch 12345678 failed", "Batch <num> failed"},
		{"hex word without digit kept", "state deadbeef", "state deadbeef"},
		{"hex word with digit suffix", "state deadbeef1", "state <id>"},
		{"units stay num", "took 250ms 12KB 0x1F", "took <num> <num> <num>"},
		{"uuid", "job (123e4567-e89b-12d3-a456-426614174000) failed", "job (<id>) failed"},
		{"numeric uuid", "job 12345678-1234-1234-1234-123456789012 failed", "job <id> failed"},
		{"id with letters and digits", "trace a1b2c3d4e5f6", "trace <id>"},
		{"id with separators", "order ORD-2026-0042", "order <id>"},
		{"short id kept", "user a1b2", "user a1b2"},
		{"class name with digit kept", "[_OrderSettlementStrategyExecutor2] Merge failed", "[_OrderSettlementStrategyExecutor2] Merge failed"},
		{"short class name with digit kept", "OrderService2: refused", "OrderService2: refused"},
		{"class name in namespace kept", "at Shop.Orders.OrderExecutor2 failed", "at Shop.Orders.OrderExecutor2 failed"},
		{"class name after namespace with digit", "at shop42.OrderExecutor2 failed", "at <id> failed"},
		{"capitalized id is not a class name", "ref Order2026A failed", "ref <id> failed"},
		{"letters only kept", "connection refused", "connection refused"},
		{"ipv4 with port", "dial 10.0.4.17:8080 failed", "dial <ip> failed"},
		{"ipv6 bracket port", "dial [2001:db8::1]:443, failed", "dial <ip>, failed"},
		{"ip in key value", "peer=10.0.4.17 up", "peer=<ip> up"},
		{"double quoted", `parse "bad input" failed`, "parse <str> failed"},
		{"single quoted", "parse 'bad input' failed", "parse <str> failed"},
		{"apostrophe is not a quote", "don't retry, it's down", "don't retry, it's down"},
		{"key value keeps key", "request_id=abc123def456 status=500", "request_id=<id> status=<num>"},
		{"padded base64 id keeps padding", "blob abcd1234efgh==", "blob <id>=="},
		{"email placeholder", "login failed for jane@example.com", "login failed for <email>"},
		{"card placeholder before numbers", "paid with 4111 1111 1111 1111", "paid with <card>"},
		{"iban placeholder not id", "to NL91ABNA0417164300", "to <iban>"},
		{"auth placeholder not id", "Authorization: Bearer 9f8e7d6c5b4a", "Authorization: <auth>"},
		{"secret key", "password=hunter2 token=12345", "password=<secret> token=<secret>"},
		{"secret key with fat arrow", `"password" => "hunter2"`, `"password" => <secret>`},
		{"secret key with fat arrow and no spaces", `"password"=>"hunter2"`, `"password"=><secret>`},
		{"quoted secret key with unquoted value", `"password": hunter2 ok`, `"password": <secret> ok`},
		{"single quoted secret key with fat arrow and unquoted value", "'password' => hunter2 ok", "'password' => <secret> ok"},
		{"quoted secret key in braces", `{"api_key": abc123}`, `{"api_key": <secret>}`},
		{"quoted secret key with equals", `"token"=abc123 ok`, `"token"=<secret> ok`},
		{"quoted key is kept, its value is not", `{"user": "bob", "n": 5}`, `{"user": <str>, "n": <num>}`},
		{"quoted span with spaces before a colon is a string", `"hello world": x ok`, "<str>: x ok"},
		{"unquoted secret key with fat arrow", "password=>hunter2 ok", "password=><secret> ok"},
		{"secret value after nbsp", "password=\u00a0hunter2 ok", "password= <secret> ok"},
		{"route number", "GET /api/v1/users/42 failed", "GET /api/v1/users/<num> failed"},
		{"route id and query number", "GET /orders/ord_7f3k2m9q?page=2 failed", "GET /orders/<id>?page=<num> failed"},
		{"segments split on & # =", "GET /a?x=1&y=ab12cd34#12 end", "GET /a?x=<num>&y=<id>#<num> end"},
		{"id then number segment", "order ORD-2026/0042", "order <id>/<num>"},
		{"key is a segment too", "ord_7f3k2m9q=1", "<id>=<num>"},
		{"ip in url", "GET http://10.0.4.17:8080/x", "GET http://<ip>/x"},
		{"userinfo url keeps host", "POST https://ci:s3cr3t@hooks.example.org:8443/hook", "POST https://<userinfo>@hooks.example.org:<num>/hook"},
		{"placeholders are not reprocessed", "<userinfo>@hooks.example.org:8443 <email> <token> <str>", "<userinfo>@hooks.example.org:<num> <email> <token> <str>"},
		{"phone placeholder", "call +31 6 1234 5678 now", "call <phone> now"},
		{"jwt placeholder", "t=eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2lnbmF0dXJl", "t=<jwt>"},
		{"personal pair", `billing_address="Main St 1"`, "billing_address=<personal>"},
		{"bind parameter", "[Parameters=[@p0='hunter2' (Size = 7)]", "[Parameters=[@p0=<personal> (Size = <num>)]"},
		{"bind parameter before closer and comma", "[Parameters=[@p0='x'], CommandType='Text', CommandTimeout='30']", "[Parameters=[@p0=<personal>], CommandType=<str>, CommandTimeout=<str>]"},
		{"epoch millis", "at 1700000000000", "at <num>"},
		{"whitespace collapsed", " a \t b\n\n c  ", "a b c"},
		{"cut at 1 KiB on a rune boundary", strings.Repeat("é", 600), strings.Repeat("é", 512)},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if got := template.Build(tc.in); got != tc.want {
				t.Errorf("Build(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}

	t.Run("messages differing only in a masked value share a template", func(t *testing.T) {
		a := template.Build("login failed for jane@example.com")
		b := template.Build("login failed for bob.smith@corp.example.com")
		if a != b {
			t.Errorf("%q != %q", a, b)
		}
	})
}

func TestBuildNumberMatchesPattern(t *testing.T) {
	oracle := regexp.MustCompile(`^[+-]?(?:0[xX][0-9a-fA-F]+|\d+(?:\.\d+)?)(?:[A-Za-z]{1,3}|%)?$`)
	alphabet := []string{"0", "1", "x", "X", "a", "g", ".", "%", "-", "٣"}
	var words []string
	var gen func(prefix string, n int)
	gen = func(prefix string, n int) {
		if prefix != "" && !strings.HasSuffix(prefix, ".") {
			words = append(words, prefix)
		}
		if n == 0 {
			return
		}
		for _, c := range alphabet {
			gen(prefix+c, n-1)
		}
	}
	gen("", 5)
	words = append(words, "0xabcd", "0xZZ", "0xg", "0x", "0X1G", "12.5ms", "1.2.3", "1.5e3", "+0x1F", "0xabcdefg")

	for _, w := range words {
		if got, want := template.Build(w) == "<num>", oracle.MatchString(w); got != want {
			t.Errorf("%q: number = %v, want %v", w, got, want)
		}
	}
}

func TestBuildPieces(t *testing.T) {
	testcases := []struct{ name, in, want string }{
		{"url query ids", "GET /users/12345/items?page=2&id=a1b2c3d4e5#frag7", "GET /users/<num>/items?page=<num>&id=<id>#frag7"},
		{"separators only", "/?&#=", "/?&#="},
		{"leading and trailing separators", "/123/", "/<num>/"},
		{"consecutive separators", "a//42==x", "a//<num>==x"},
		{"unchanged", "/api/v1/users", "/api/v1/users"},
		{"non-ascii pieces", "/héllo/42/wörld", "/héllo/<num>/wörld"},
		{"uuid path", "/jobs/123e4567-e89b-12d3-a456-426614174000/run", "/jobs/<id>/run"},
		{"uppercase uuid", "ID=123E4567-E89B-12D3-A456-426614174000", "ID=<id>"},
		{"uuid one digit short", "12345678-1234-1234-1234-12345678901", "12345678-1234-1234-1234-12345678901"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if got := template.Build(tc.in); got != tc.want {
				t.Errorf("Build(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
