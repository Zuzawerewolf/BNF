import type { NextConfig } from "next";
import { AVATAR_HOSTS } from "./src/config/avatar-hosts";

// cacheComponents desligado: o cache de 8 h usa fetch(..., { next: { revalidate } }) (seção 3 do plano)
const nextConfig: NextConfig = {
  images: {
    remotePatterns: AVATAR_HOSTS.map((hostname) => ({
      protocol: "https",
      hostname,
    })),
  },
  turbopack: {
    rules: {
      "*.css": {
        loaders: ["@tailwindcss/turbopack"],
        as: "*.css",
      },
    },
  },
};

export default nextConfig;
