package kerrors

import stderrors "errors"

type Code string

const (
	CodeInvalidArgument         Code = "invalid_argument"
	CodeUnauthenticated         Code = "unauthenticated"
	CodePermissionDenied        Code = "permission_denied"
	CodeNotFound                Code = "not_found"
	CodeConflict                Code = "conflict"
	CodeInternal                Code = "internal"
	CodeRateLimited             Code = "rate_limited"
	CodeChannelNotFound         Code = "channel_not_found"
	CodeChannelNameConflict     Code = "channel_name_conflict"
	CodeChannelTypeUnknown      Code = "channel_type_unknown"
	CodeChannelConfigInvalid    Code = "channel_config_invalid"
	CodeCredentialDecryptFailed Code = "credential_decrypt_failed"
	CodeTemplateNotFound        Code = "template_not_found"
	CodeTemplateNameConflict    Code = "template_name_conflict"
	CodeTemplateRenderFailed    Code = "template_render_failed"
	CodeSendJobNotFound         Code = "send_job_not_found"
	CodeChannelDisabled         Code = "channel_disabled"
	CodeIdempotencyConflict     Code = "idempotency_conflict"
	CodeNotReady                Code = "not_ready"
)

type Error struct {
	Code    Code           `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
	cause   error
}

func New(code Code, msg string) *Error { return &Error{Code: code, Message: msg} }

func Wrap(code Code, msg string, cause error) *Error {
	return &Error{Code: code, Message: msg, cause: cause}
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.cause }

func CodeOf(err error) Code {
	var e *Error
	if stderrors.As(err, &e) {
		return e.Code
	}
	return CodeInternal
}

func HTTPStatus(code Code) int {
	switch code {
	case CodeInvalidArgument, CodeChannelConfigInvalid, CodeChannelTypeUnknown, CodeChannelDisabled, CodeTemplateRenderFailed:
		return 400
	case CodeUnauthenticated:
		return 401
	case CodePermissionDenied:
		return 403
	case CodeNotFound, CodeChannelNotFound, CodeTemplateNotFound, CodeSendJobNotFound:
		return 404
	case CodeConflict, CodeChannelNameConflict, CodeTemplateNameConflict, CodeIdempotencyConflict:
		return 409
	case CodeRateLimited:
		return 429
	case CodeNotReady:
		return 503
	default:
		return 500
	}
}
