package portal

import (
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strings"
)

var srunBase64 = base64.NewEncoding("LVoJPiCN2R8G90yg+hmFHuacZ1OWMnrsSTXkYpUq/3dlbfKwv6xztjI7DeBE45QA")

func words(data []byte, includeLength bool) []uint32 {
	result := make([]uint32, (len(data)+3)/4)
	for i, value := range data {
		result[i/4] |= uint32(value) << (8 * (i % 4))
	}
	if includeLength {
		result = append(result, uint32(len(data)))
	}
	return result
}

func xencode(data, token []byte) []byte {
	values := words(data, true)
	if len(values) == 1 {
		values = append(values, 0)
	}
	var key [4]uint32
	copy(key[:], words(token, false))
	var sum uint32
	z := values[len(values)-1]
	for round := 0; round < 6+52/len(values); round++ {
		sum += 0x9e3779b9
		e := int(sum>>2) & 3
		for i := range values {
			y := values[(i+1)%len(values)]
			mix := (z >> 5) ^ (y << 2)
			mix += ((y >> 3) ^ (z << 4)) ^ (sum ^ y)
			mix += key[(i&3)^e] ^ z
			values[i] += mix
			z = values[i]
		}
	}
	encoded := make([]byte, 4*len(values))
	for i, word := range values {
		binary.LittleEndian.PutUint32(encoded[4*i:], word)
	}
	return encoded
}

func loginForm(username, password, ip, acID, token string) (url.Values, error) {
	// Keep field order and ASCII escapes consistent with the Python client.
	payload := struct {
		Username string `json:"username"`
		Password string `json:"password"`
		IP       string `json:"ip"`
		ACID     string `json:"acid"`
		Encoding string `json:"enc_ver"`
	}{username, password, ip, acID, "srun_bx1"}
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(payload); err != nil {
		return nil, err
	}
	plain := asciiJSON(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
	info := "{SRBX1}" + srunBase64.EncodeToString(xencode(plain, []byte(token)))
	mac := hmac.New(md5.New, []byte(token))
	mac.Write([]byte(password))
	digest := hex.EncodeToString(mac.Sum(nil))
	const n, authType = "200", "1"
	checksum := sha1.Sum([]byte(token + strings.Join([]string{
		username, digest, acID, ip, n, authType, info,
	}, token)))
	return url.Values{
		"action": {"login"}, "username": {username}, "password": {"{MD5}" + digest},
		"ip": {ip}, "ac_id": {acID}, "info": {info}, "n": {n}, "type": {authType},
		"chksum": {hex.EncodeToString(checksum[:])}, "os": {"Windows NT"},
		"name": {"Windows"}, "double_stack": {"0"},
	}, nil
}

func asciiJSON(data []byte) []byte {
	const hexDigits = "0123456789abcdef"
	out := make([]byte, 0, len(data))
	appendEscape := func(unit rune) {
		out = append(out, '\\', 'u', hexDigits[unit>>12&15], hexDigits[unit>>8&15],
			hexDigits[unit>>4&15], hexDigits[unit&15])
	}
	for _, char := range string(data) {
		switch {
		case char < 127:
			out = append(out, byte(char))
		case char <= 0xffff:
			appendEscape(char)
		default:
			char -= 0x10000
			appendEscape(0xd800 + (char >> 10))
			appendEscape(0xdc00 + (char & 0x3ff))
		}
	}
	return out
}
