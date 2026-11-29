package rn301

import "fmt"

// ErrorKind classifies an error so callers (like the CLI) can map it to an
// exit code or a JSON error code.
type ErrorKind string

const (
	KindStandby      ErrorKind = "standby"              // RC 4: receiver in standby / not ready yet
	KindInvalidValue ErrorKind = "invalid_value"        // RC 3: value not accepted
	KindUnsupported  ErrorKind = "unsupported_on_input" // HTTP 400, or a command that needs a different input
	KindUPnP         ErrorKind = "upnp"                 // AVTransport SOAP fault
	KindTimeout      ErrorKind = "timeout"              // gave up waiting for a state on the receiver
	KindNetwork      ErrorKind = "network"              // receiver unreachable / HTTP timeout
	KindUsage        ErrorKind = "usage"                // invalid argument, detected before sending
	KindProtocol     ErrorKind = "protocol"             // unexpected reply
)

// Error is returned by every Client method that fails.
type Error struct {
	Kind     ErrorKind
	RC       int // YNC response code, when the receiver sent one
	UPnPCode int // UPnP errorCode, for KindUPnP
	Msg      string
}

func (e *Error) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	return string(e.Kind)
}

func errorf(kind ErrorKind, format string, args ...any) *Error {
	return &Error{Kind: kind, Msg: fmt.Sprintf(format, args...)}
}

func usageErr(format string, args ...any) *Error {
	return errorf(KindUsage, format, args...)
}

func rcError(rc int) *Error {
	switch rc {
	case 3:
		return &Error{Kind: KindInvalidValue, RC: 3, Msg: "value not accepted by the receiver (RC 3)"}
	case 4:
		return &Error{Kind: KindStandby, RC: 4, Msg: "receiver is in standby or not ready (RC 4)"}
	default:
		return &Error{Kind: KindProtocol, RC: rc, Msg: fmt.Sprintf("receiver answered RC %d", rc)}
	}
}
