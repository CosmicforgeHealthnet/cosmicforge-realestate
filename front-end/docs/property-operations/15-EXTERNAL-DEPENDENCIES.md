# External dependencies

The backend activation register records the actual state of OTP delivery, Firebase, Media storage and scanning, Verification, CF Meet, payment sandbox, and commercial providers. The app uses configured gateway services. It does not activate providers or move funds. Current Windows local gateway rehearsal reaches the Notification startup boundary and fails because capture-file mode is intentionally unavailable on Windows. The five targeted service integration tests use a separate isolated database and in-process delivery doubles.

[Backend activation register](../../../docs/implementation/system-closure/EXTERNAL_ACTIVATION_REGISTER.md)
