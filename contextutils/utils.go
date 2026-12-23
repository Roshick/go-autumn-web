package contextutils

import (
	"context"
	"fmt"
)

type contextKey[B any] struct{}

func WithValue[B any](ctx context.Context, value B) context.Context {
	return context.WithValue(ctx, contextKey[B]{}, value)
}

func GetValue[B any](ctx context.Context) *B {
	if value := ctx.Value(contextKey[B]{}); value != nil {
		typedValue, ok := value.(B)
		if !ok {
			return nil
		}
		return &typedValue
	}
	return nil
}

func MustGetValue[B any](ctx context.Context) B {
	value, ok := ctx.Value(contextKey[B]{}).(B)
	if !ok {
		panic(fmt.Sprintf("contextutils: value of type %T is not stored in the context", value))
	}
	return value
}
