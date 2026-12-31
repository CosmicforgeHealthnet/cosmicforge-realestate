# External dependencies

The backend activation register records the actual state of OTP delivery, Firebase, Media storage and scanning, Verification, CF Meet, payment sandbox and commercial providers. The app uses configured gateway services. This implementation did not activate providers or move funds.

Notification's development capture-file mode is intentionally unavailable on Windows. The isolated cross-service Go harness uses local SMTP capture for email on Windows. The professional identity rehearsal reached its final phone-verification step and timed out because that fallback only captures email. The sandbox payment and other local test doubles remain confined to the rehearsal.

[Backend activation register](../../../docs/implementation/system-closure/EXTERNAL_ACTIVATION_REGISTER.md)

The approved privacy notice and version are still needed for new grants. Existing consent withdrawal remains available without them. The synthetic notice is confined to automated tests.
