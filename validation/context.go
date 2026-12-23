package validation

import (
	"context"
	"fmt"
)

type requestBodyContextKey[B any] struct{}

// RequestBodyFromContext returns the request body stored in ctx. It returns the zero value of B when
// no body is stored in the context, and panics when a value of an unexpected type is stored.
func RequestBodyFromContext[B any](ctx context.Context) B {
	value := ctx.Value(requestBodyContextKey[B]{})
	typedValue, ok := value.(B)
	if !ok {
		if value == nil {
			var zero B
			return zero
		}
		panic(fmt.Sprintf("validation: value of type %T is not stored in the context", value))
	}
	return typedValue
}
