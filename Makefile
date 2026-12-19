PYTHON ?= python3

.PHONY: help structure provider-check

help:
	@echo "CosmicForge Real Estate"
	@echo "  make provider-check  Verify Vendor and Artisan inventories and staging inputs offline"
	@echo "  make structure  Show top-level architecture directories"

structure:
	@find apps gateway services integrations shared contracts infrastructure firebase scripts tests docs -maxdepth 2 -type d 2>/dev/null | sort

provider-check:
	$(PYTHON) scripts/contracts/render_provider_inventory.py --check
	$(PYTHON) scripts/contracts/render_provider_matrix.py --check
	$(PYTHON) scripts/contracts/render_provider_operations.py --check
	$(PYTHON) scripts/ci/provider_operations.py
	$(PYTHON) scripts/ci/provider_integrity.py
	$(PYTHON) scripts/ci/test_provider_operations.py
	$(PYTHON) scripts/ci/test_provider_evidence.py
	$(PYTHON) scripts/ci/check-provider-staging.py
