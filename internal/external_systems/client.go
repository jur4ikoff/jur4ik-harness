package externalsystems

import "github.com/jur4ikoff/jur4ik-harness.git/internal/domain"

type Client interface {
	domain.LLMProvider
	domain.Embedder
}
