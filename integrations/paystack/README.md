# Paystack integration

Optional. CosmicForge Pay is the payment gateway; see [the guide](../../docs/deployment/cosmicforge-pay.md). The Paystack adapter for **payment-service only** stays for installations that already use it.

No user-domain service may call Paystack directly. Payment state, ledger, refunds, payouts, settlement and reconciliation remain owned by payment-service.
