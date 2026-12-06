import type { NextConfig } from "next";

// cacheComponents desligado: o cache de 8 h usa fetch(..., { next: { revalidate } }) (seção 3 do plano)
const nextConfig: NextConfig = {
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
