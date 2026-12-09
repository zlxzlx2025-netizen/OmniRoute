// Package hashx 提供平台内使用的哈希函数：
// MurmurHash3（确定性分桶、一致性哈希）与加盐 SHA-256（敏感名单存储）。
package hashx

import (
	"crypto/sha256"
	"encoding/hex"
	"math/bits"
)

// Murmur3 计算 32 位 MurmurHash3（x86_32 变体）。
func Murmur3(data []byte, seed uint32) uint32 {
	const (
		c1 = 0xcc9e2d51
		c2 = 0x1b873593
	)
	h := seed
	n := len(data)
	nblocks := n / 4
	for i := 0; i < nblocks; i++ {
		k := uint32(data[i*4]) | uint32(data[i*4+1])<<8 | uint32(data[i*4+2])<<16 | uint32(data[i*4+3])<<24
		k *= c1
		k = bits.RotateLeft32(k, 15)
		k *= c2
		h ^= k
		h = bits.RotateLeft32(h, 13)
		h = h*5 + 0xe6546b64
	}
	tail := data[nblocks*4:]
	var k uint32
	switch len(tail) {
	case 3:
		k ^= uint32(tail[2]) << 16
		fallthrough
	case 2:
		k ^= uint32(tail[1]) << 8
		fallthrough
	case 1:
		k ^= uint32(tail[0])
		k *= c1
		k = bits.RotateLeft32(k, 15)
		k *= c2
		h ^= k
	}
	h ^= uint32(n)
	h ^= h >> 16
	h *= 0x85ebca6b
	h ^= h >> 13
	h *= 0xc2b2ae35
	h ^= h >> 16
	return h
}

// Murmur3String 是 Murmur3 的字符串便捷形式。
func Murmur3String(s string, seed uint32) uint32 { return Murmur3([]byte(s), seed) }

// Bucket 把 key+salt 确定性地映射到 [0,100)，用于灰度分桶。
// 同一个 key 在同一个 salt 下永远落在同一个桶；更换 salt 即可换一批用户。
func Bucket(key, salt string) int {
	return int(Murmur3String(key+"\x00"+salt, 0) % 100)
}

// SaltedSHA256 返回 hex(sha256(salt + ":" + value))，用于名单脱敏存储。
func SaltedSHA256(salt, value string) string {
	sum := sha256.Sum256([]byte(salt + ":" + value))
	return hex.EncodeToString(sum[:])
}
