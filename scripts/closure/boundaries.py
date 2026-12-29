"""One owner for each outside dependency, checked against the Go source.

Files belong to the Media & Document service, messages to Notification, money
providers to Payment. No service holds a client of an AI provider: automation
stays behind the interfaces kept for CosmicForge AI. Host names may stand only
in the service that owns the dependency.
"""
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parents[2]
OWNERS = {
    "object storage": (r"aws-sdk-go|minio-go|cloud\.google\.com/go/storage|\bPutObject\b", "services/media-document-service/"),
    "message delivery": (r"net/smtp|api\.sendgrid|termii|twilio|fcm\.googleapis|mailgun|postmark", "services/notification-service/"),
    "money providers": (r"api\.paystack\.co|flutterwave|api\.stripe\.com|\bcufs\b|cosmicforge[ -]?pay", "services/payment-service/"),
    "video meetings": (r"api\.cfmeet\.com|livekit|zoom\.us|agora\.io", "services/property-operations-service/origins/business/internal/integrations/cfmeet/"),
    "AI providers": (r"openai|anthropic\.com|generativelanguage|api\.mistral|cohere\.ai|langchain", None),
    "password storage": (r"golang\.org/x/crypto/(?:bcrypt|argon2|scrypt)|shared/go/passwords\"", "shared/go/passwords/"),  # only the archived origins import it
}


def main():
    errors = []
    files = [f for top in ("gateway", "services", "shared") for f in (ROOT / top).rglob("*.go")
             if not f.name.endswith("_test.go") and "tests" not in f.parts]
    if len(files) < 1000:
        raise SystemExit(f"only {len(files)} source files found")
    for f in files:
        name, text = f.relative_to(ROOT).as_posix(), f.read_text(encoding="utf-8")
        code = re.sub(r"(?m)^\s*//.*$", "", text)
        for what, (pattern, owner) in OWNERS.items():
            hit = re.search(pattern, code, re.I)
            if hit and not (owner and name.startswith(owner)):
                errors.append(f"{name}: {what} ({hit[0]}) belongs to {owner or 'no service'}")
    print("\n".join(errors) or f"{len(files)} source files keep {len(OWNERS)} boundaries")
    sys.exit(bool(errors))


if __name__ == "__main__":
    main()
