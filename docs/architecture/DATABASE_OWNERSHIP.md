# Database Ownership

Every microservice owns exactly one PostgreSQL database boundary.

| Service | Database | Account authority |
|---|---|---|
| marketplace-service | marketplace_db | Marketplace accounts |
| property-operations-service | property_operations_db | Personal and company workspaces with separate, origin-qualified authorities |
| property-manager-service | property_manager_db | Property-manager accounts |
| vendor-artisan-service | artisan_db | Vendor and Artisan workspaces, accounts, operational records and payment references |
| professional-services-service | professional_services_db | Professional-provider accounts |
| admin-service | admin_db | Platform-admin accounts |
| verification-service | verification_db | None |
| payment-service | payment_db | None |
| notification-service | notification_db | None |
| media-document-service | media_document_db | None |

In the consolidated staging configuration, the former Owner and Business databases are read-only import sources after the writer freeze. Their origin schemas share the Property Operations database boundary. Their account IDs, signing authorities and permissions stay distinct.

The API Gateway owns no business database.

There is no shared identity database.

## Rules

1. A service receives credentials only for its own database.
2. Cross-database reads/writes are prohibited.
3. Each user-domain service persists and authorizes its own users/accounts.
4. Shared services receive authenticated actor/domain context through internal API contracts; they do not own user credentials.
5. Cross-service reads/actions use authenticated internal APIs.
6. Asynchronous propagation uses versioned NATS events.
7. Database schemas are private implementation details, not integration contracts.
