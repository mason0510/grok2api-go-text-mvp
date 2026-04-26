package httpserver

import "context"

type contextKey string

type authAuditInfo struct {
	Name   string
	Source string
	Remark string
}

const (
	requestIDKey     contextKey = "request_id"
	authKeyNameKey   contextKey = "auth_key_name"
	authKeySourceKey contextKey = "auth_key_source"
	authKeyRemarkKey contextKey = "auth_key_remark"
	authAuditInfoKey contextKey = "auth_audit_info"
)

func withRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDKey, requestID)
}

func requestIDFromContext(ctx context.Context) string {
	value, _ := ctx.Value(requestIDKey).(string)
	return value
}

func withAuthAuditInfo(ctx context.Context) context.Context {
	if authAuditInfoFromContext(ctx) != nil {
		return ctx
	}
	return context.WithValue(ctx, authAuditInfoKey, &authAuditInfo{})
}

func authAuditInfoFromContext(ctx context.Context) *authAuditInfo {
	value, _ := ctx.Value(authAuditInfoKey).(*authAuditInfo)
	return value
}

func withAuthKeyName(ctx context.Context, name string) context.Context {
	if value := authAuditInfoFromContext(ctx); value != nil {
		value.Name = name
	}
	return context.WithValue(ctx, authKeyNameKey, name)
}

func authKeyNameFromContext(ctx context.Context) string {
	if value, _ := ctx.Value(authKeyNameKey).(string); value != "" {
		return value
	}
	if value := authAuditInfoFromContext(ctx); value != nil {
		return value.Name
	}
	return ""
}

func withAuthKeySource(ctx context.Context, source string) context.Context {
	if value := authAuditInfoFromContext(ctx); value != nil {
		value.Source = source
	}
	return context.WithValue(ctx, authKeySourceKey, source)
}

func authKeySourceFromContext(ctx context.Context) string {
	if value, _ := ctx.Value(authKeySourceKey).(string); value != "" {
		return value
	}
	if value := authAuditInfoFromContext(ctx); value != nil {
		return value.Source
	}
	return ""
}

func withAuthKeyRemark(ctx context.Context, remark string) context.Context {
	if value := authAuditInfoFromContext(ctx); value != nil {
		value.Remark = remark
	}
	return context.WithValue(ctx, authKeyRemarkKey, remark)
}

func authKeyRemarkFromContext(ctx context.Context) string {
	if value, _ := ctx.Value(authKeyRemarkKey).(string); value != "" {
		return value
	}
	if value := authAuditInfoFromContext(ctx); value != nil {
		return value.Remark
	}
	return ""
}
