# Archived property services

[Property Operations](../services/property-operations-service) is the combined service for Individual Owner and Business Operations. Its [Owner module](../services/property-operations-service/origins/owner) and [Business module](../services/property-operations-service/origins/business) contain the code that runs in the combined API and worker.

The original [Individual Owner](individual-owner-service) and [Business Operations](business-operations-service) trees here provide the historical migration and test fixtures. They are outside the active Go workspace and staging deployment. The consolidation uses these sources to compare the original migration chains and rerun their 420 integration tests through the combined service.
