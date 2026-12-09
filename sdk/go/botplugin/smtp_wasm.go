//go:build wasip1

package botplugin

import (
	"encoding/json"
	"fmt"
	"unsafe"
)

//go:wasmimport octopus smtp_request
func hostSMTPRequest(reqPtr, reqLen uint32) int32

//go:wasmimport octopus smtp_response_len
func hostSMTPResponseLen(handle int32) uint32

//go:wasmimport octopus smtp_response_read
func hostSMTPResponseRead(handle int32, ptr, capacity uint32) uint32

//go:wasmimport octopus smtp_response_close
func hostSMTPResponseClose(handle int32)

type wireSMTPReq struct {
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Username string   `json:"username"`
	Password string   `json:"password"`
	From     string   `json:"from"`
	To       []string `json:"to"`
	Subject  string   `json:"subject"`
	Body     string   `json:"body"`
	HTML     bool     `json:"html,omitempty"`
	UseTLS   bool     `json:"use_tls,omitempty"`
}

// SMTPDo 邮件出站：序列化请求后走 host import（net/smtp 在 host 侧执行）。
func SMTPDo(req SMTPRequest) (SMTPResponse, error) {
	raw, _ := json.Marshal(wireSMTPReq{
		Host: req.Host, Port: req.Port, Username: req.Username, Password: req.Password,
		From: req.From, To: req.To, Subject: req.Subject, Body: req.Body,
		HTML: req.HTML, UseTLS: req.UseTLS,
	})
	ptr := alloc(uint32(len(raw)))
	copy(bytesAt(ptr, uint32(len(raw))), raw)
	handle := hostSMTPRequest(ptr, uint32(len(raw)))
	allocs.Delete(ptr)
	if handle < 0 {
		return SMTPResponse{}, fmt.Errorf("host smtp error %d", handle)
	}
	defer hostSMTPResponseClose(handle)

	n := hostSMTPResponseLen(handle)
	if n == 0 {
		return SMTPResponse{}, fmt.Errorf("empty host smtp response")
	}
	buf := make([]byte, n)
	bptr := uint32(uintptr(unsafe.Pointer(&buf[0])))
	if got := hostSMTPResponseRead(handle, bptr, n); got != n {
		return SMTPResponse{}, fmt.Errorf("short host smtp read")
	}
	var out SMTPResponse
	if err := json.Unmarshal(buf, &out); err != nil {
		return SMTPResponse{}, err
	}
	return out, nil
}
