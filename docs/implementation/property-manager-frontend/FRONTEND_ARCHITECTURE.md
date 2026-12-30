# Clients and boundaries

Web uses a Node gateway adapter, React, TypeScript and Vite. Its public operation registry is generated from a pinned, classified route list. The browser sends a session handle and the adapter supplies the bearer, serializes refresh per session and retries only safe reads. The HTTPS deployment uses a dedicated PostgreSQL session store across replicas. Transactions lock an individual session only during a credential update. Login and recovery records are encrypted separately. Local loopback development without a store loses sessions on restart.

Native Flutter uses the same contract with separate generated Dart types and an HTTP transport. OS secure storage holds origin-scoped tokens and account-specific downloaded visits. The app reloads visible data on resume. Offline records are available inside a signed-in workspace. Cold startup currently needs a live identity read.

Ownership, appointment, staff and operational decisions remain server-side. Clients must not turn a dashboard count or a completed tutorial into a permission. No manager client imports an owner frontend or an internal API.

Web field work uses idb-keyval and Web Locks with authenticated encryption for visits and pending work. The queue is limited to 20 visits per workspace, 100 operations per visit and three pending JPEG or PNG photographs up to 5 MB each per visit. Live task versions and assignees are rechecked before uploading. Media tickets persist during scanning and submission retries use the original client operation ID. Open and finish an inspection while online.

The web entry bundle includes the workspace, dashboard and encrypted field queue. Route code and account recovery load on demand. A saved dashboard reorders the current records in place. The browser receives a generated anonymous-operation list. Full routing metadata remains on the session server.
