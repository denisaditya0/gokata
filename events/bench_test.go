package events

import "testing"

const benchLine = `{"name":"Login","error":"status 500 supersecretvalue at https://user:hunter22@example.com/x?access_token=abcdefgh99","note":"${DB_PASSWORD}"}`

func BenchmarkRedactText(b *testing.B) {
	b.Setenv("GOKATA_BENCH_TOKEN", "supersecretvalue")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		RedactText(benchLine)
	}
}

func BenchmarkRedactorText(b *testing.B) {
	b.Setenv("GOKATA_BENCH_TOKEN", "supersecretvalue")
	redactor := NewRedactor()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		redactor.Text(benchLine)
	}
}
