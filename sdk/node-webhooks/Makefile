NODE ?= node

.PHONY: test check
test: check
	$(NODE) --test *.test.mjs

check:
	$(NODE) --check verify.mjs
