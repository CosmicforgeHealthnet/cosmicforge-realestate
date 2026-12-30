import type { NextConfig } from "next";

const config: NextConfig = {
  poweredByHeader: false,
  devIndicators: false,
  distDir: process.env.NODE_ENV === "development" && process.env.OWNESTO_REVIEW === "local" ? ".next-review" : process.env.OWNESTO_BROWSER_TEST === "1" ? ".next-e2e" : ".next",
  agentRules: false,
  async headers() {
    return [{
      source: "/:path*",
      headers: [
        { key: "Referrer-Policy", value: "no-referrer" },
        { key: "X-Content-Type-Options", value: "nosniff" },
        { key: "X-Frame-Options", value: "DENY" },
      ],
    }];
  },
};

export default config;
