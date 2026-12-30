# Performance evidence

Local Windows production builds report Vite bundle sizes. Bundle size is not a user timing measurement. The test browser uses localhost and simulated records. No field LCP, INP or CLS verdict is available. The portfolio count cap was removed, but the service still materialises results before pagination.

Before release measure representative cold starts, navigation and form interactions on constrained devices, then repeat with 100 and 1,000 authorised properties and deep histories. Record device, throttling, sample count and percentile. Required targets are LCP at most 2.5 seconds, INP at most 200 ms and CLS at most 0.1.
