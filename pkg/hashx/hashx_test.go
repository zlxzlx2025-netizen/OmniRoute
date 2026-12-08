package hashx

import "testing"

func TestMurmur3KnownVectors(t *testing.T) {
	cases := []struct {
		in   string
		seed uint32
		want uint32
	}{
		{"", 0, 0},
		{"", 1, 0x514E28B7},
		{"hello", 0, 0x248BFA47},
		{"Hello, world!", 1234, 0xFAF6CDB3},
		{"The quick brown fox jumps over the lazy dog", 0x9747b28c, 0x2FA826CD},
	}
	for _, c := range cases {
		if got := Murmur3String(c.in, c.seed); got != c.want {
			t.Errorf("Murmur3(%q,%d)=%#x want %#x", c.in, c.seed, got, c.want)
		}
	}
}

func TestBucketStableAndUniform(t *testing.T) {
	if Bucket("13900000001", "s1") != Bucket("13900000001", "s1") {
		t.Fatal("bucket not deterministic")
	}
	counts := make([]int, 100)
	for i := 0; i < 100000; i++ {
		counts[Bucket(string(rune('a'+i%26))+itoa(i), "salt")]++
	}
	for b, c := range counts {
		if c < 800 || c > 1200 {
			t.Fatalf("bucket %d count %d not uniform", b, c)
		}
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}
