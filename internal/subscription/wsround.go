package subscription

import "context"

type verificationRoundKey struct{}

// WithVerificationRound shares freshly measured WS verdicts only across
// subscriptions generated in this automatic publication round.
func WithVerificationRound(ctx context.Context) context.Context {
	return context.WithValue(ctx, verificationRoundKey{}, newWSCache())
}

func verificationRound(ctx context.Context) *wsVerdictCache {
	cache, _ := ctx.Value(verificationRoundKey{}).(*wsVerdictCache)
	return cache
}
