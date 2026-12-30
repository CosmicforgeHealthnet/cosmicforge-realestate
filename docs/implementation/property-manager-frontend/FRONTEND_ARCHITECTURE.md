# Clients and boundaries

Web uses a Node gateway adapter, React, TypeScript and Vite. Its public operation registry is generated from a pinned, classified route list. The browser sends a session handle and the adapter supplies the bearer, serializes refresh per session and retries only safe reads. Restarting this process requires sign-in. Replicas need shared session storage and coordinated rotation before deployment.

Native Flutter uses the same contract with separate generated Dart types and an HTTP transport. OS secure storage holds origin-scoped tokens and account-specific downloaded visits. The app reloads visible data on resume. Offline records are available inside a signed-in workspace. Cold startup currently needs a live identity read.

Ownership, appointment, staff and operational decisions remain server-side. Clients must not turn a dashboard count or a completed tutorial into a permission. No manager client imports an owner frontend or an internal API.
