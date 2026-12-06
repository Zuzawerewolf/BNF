import Link from "next/link";
import { Suspense } from "react";
import { siteConfig } from "@/config/site";
import { getGroupData } from "@/lib/group";
import { NavTabs } from "./nav-tabs";
import { UpdatedAgo } from "./updated-ago";

async function LastUpdate() {
  const { fetchedAt } = await getGroupData();
  return fetchedAt ? <UpdatedAgo iso={fetchedAt} /> : null;
}

export function SiteHeader() {
  return (
    <header className="sticky top-0 z-40 border-b border-border bg-background/90 backdrop-blur">
      <div className="mx-auto flex h-14 w-full max-w-7xl items-center gap-4 px-4 sm:px-6">
        <Link
          href="/"
          className="font-display text-2xl font-bold tracking-wider text-primary"
        >
          {siteConfig.name}
        </Link>
        <NavTabs />
        <div className="ml-auto hidden text-xs text-muted-foreground sm:block">
          <Suspense fallback={null}>
            <LastUpdate />
          </Suspense>
        </div>
      </div>
    </header>
  );
}
