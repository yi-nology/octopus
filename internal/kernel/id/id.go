package id

import "github.com/oekit/authx/uidgen"

// Generator 文本主键生成器（DI 缝：app 层只依赖接口，测试可注入固定序列）。
type Generator interface{ New() string }

// ULID 基于 oekit/authx/uidgen：26 字符、按时间有序、进程内严格单调
// （同一毫秒熵递增，时钟回拨冻结毫秒不回退），零第三方依赖
// （crypto/rand + 标准库）——替代此前对 oklog/ulid 的直连。
type ULID struct{}

func NewULID() *ULID { return &ULID{} }

func (*ULID) New() string { return uidgen.ULID() }
