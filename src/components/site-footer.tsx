import Image from "next/image";
import { siteConfig } from "@/config/site";

export function SiteFooter() {
  return (
    <footer className="border-t border-border">
      <div className="mx-auto flex w-full max-w-7xl flex-col items-center gap-3 px-4 py-6 text-xs text-muted-foreground sm:flex-row sm:justify-between sm:px-6">
        <p>{siteConfig.name} · ranking do grupo. Data Provided by Leetify.</p>
        {/* Logo oficial, sem modificação (diretrizes do Leetify, seção 1 e 3.2) */}
        <a
          href="https://leetify.com/"
          target="_blank"
          rel="noopener noreferrer"
        >
          <Image
            src="/leetify/data-provided-by-leetify.png"
            alt="Data Provided by Leetify"
            width={150}
            height={64}
          />
        </a>
      </div>
    </footer>
  );
}
