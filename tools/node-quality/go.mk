# Use the same pinned binary, config and extra checks as the module's CI job.
.PHONY: format-staged lint-push
format-staged: $(LINT)
	xargs -0 "$(LINT)" fmt

lint-push: $(LINT)
	cd "$(SCOPE)" && xargs -0 "$(LINT)" fmt --diff < "$(INPUTS)/files"
	cd "$(SCOPE)" && xargs -0 "$(LINT)" run --enable="$(CHANGED_LINES)" --new-from-patch="$(INPUTS)/changes.patch" < "$(INPUTS)/packages"
