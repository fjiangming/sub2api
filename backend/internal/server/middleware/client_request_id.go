package middleware

import (
	"context"
	"regexp"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

const clientRequestIDHeader = "X-Client-Request-ID"
const detectorTraceIDHeader = "X-Sub2API-Detector-Trace"

var detectorTraceIDPattern = regexp.MustCompile(`^dd_[A-Za-z0-9_-]{16,55}$`)

// normalizeDetectorTraceID accepts only the detector's bounded, namespaced
// marker. Invalid values are ignored rather than entering billing identifiers.
func normalizeDetectorTraceID(value string) string {
	value = strings.TrimSpace(value)
	if !detectorTraceIDPattern.MatchString(value) {
		return ""
	}
	return value
}

// ClientRequestID ensures every request has a unique client_request_id in request.Context().
//
// This is used by the Ops monitoring module for end-to-end request correlation.
func ClientRequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request == nil {
			c.Next()
			return
		}

		ctx := c.Request.Context()
		if traceID := normalizeDetectorTraceID(c.GetHeader(detectorTraceIDHeader)); traceID != "" {
			ctx = context.WithValue(ctx, ctxkey.DetectorTraceID, traceID)
			c.Request = c.Request.WithContext(ctx)
		}

		if v, _ := ctx.Value(ctxkey.ClientRequestID).(string); strings.TrimSpace(v) != "" {
			var valid bool
			v, valid = normalizeCorrelationID(v)
			if !valid {
				v = uuid.New().String()
			}
			c.Header(clientRequestIDHeader, v)
			ctx = context.WithValue(ctx, ctxkey.ClientRequestID, v)
			c.Request = c.Request.WithContext(ctx)
			c.Next()
			return
		}

		id := uuid.New().String()
		c.Header(clientRequestIDHeader, id)
		ctx = context.WithValue(ctx, ctxkey.ClientRequestID, id)
		requestLogger := logger.FromContext(ctx).With(zap.String("client_request_id", strings.TrimSpace(id)))
		ctx = logger.IntoContext(ctx, requestLogger)
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}
