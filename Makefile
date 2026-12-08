# Generated API clients. Run from the repository root.
#   make specs                                  refresh all of them from the API
#   make specs SRC="account=a.json cron=c.json" refresh chosen services
#   make generate                               regenerate from the pinned specs
#   make check-generated                        fail if they are out of step

.PHONY: specs generate check-generated

specs:
	go run ./internal/specs refresh $(SRC)

generate:
	go run ./internal/specs generate

check-generated:
	go run ./internal/specs check
