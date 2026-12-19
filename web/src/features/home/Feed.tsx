// SPDX-License-Identifier: AGPL-3.0-only
import { memo, useState, type ReactNode } from "react";
import { Link } from "react-router";
import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import {
  ArrowDownToLine,
  Beer,
  Boxes,
  CheckCircle2,
  CircleAlert,
  Clapperboard,
  FilePen,
  FilePlus2,
  FileX2,
  FolderInput,
  Music,
  PackageCheck,
  Sparkles,
  Tv,
} from "lucide-react";
import { api, qs } from "@/lib/api";
import { ago } from "@/lib/format";
import { cn } from "@/lib/cn";
import { useCapabilities } from "@/app/session";
import { Card, CardHeader, IconChip, type Tint } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/misc";
import { useTorrents } from "@/features/torrents/api";
import { mediaThumb, useMediaActivity, type MediaItem } from "@/features/media/api";
import { addedDetail, groupWatched, mediaEpisode, mediaLabel, newestFirst, providerName, type Watched } from "@/features/media/labels";
import type { AuditEntry } from "@/features/system/Audit";

/*
 * Home's Activity card: recent history (media servers, installed updates, downloads, files), from data Wargo already has.
 * Live activity and problems live in the notifications panel.
 * It reuses the queries (and caches) of the pages it summarises, polled
 * gently (1 to 5 minutes), and adds no background work on the server.
 */

const fileVerb: Record<string, [string, ReactNode]> = {
  "files.upload": ["Uploaded", <FilePlus2 key="i" />],
  "files.create": ["Created", <FilePlus2 key="i" />],
  "files.mkdir": ["New folder", <FilePlus2 key="i" />],
  "files.write": ["Edited", <FilePen key="i" />],
  "files.rename": ["Renamed", <FilePen key="i" />],
  "files.move": ["Moved", <FolderInput key="i" />],
  "files.copy": ["Copied", <FolderInput key="i" />],
  "files.extract": ["Extracted", <FolderInput key="i" />],
  "files.archive": ["Compressed", <FolderInput key="i" />],
  "files.trash": ["Moved to trash", <FileX2 key="i" />],
  "files.delete": ["Deleted", <FileX2 key="i" />],
};

/** Finished update installs, from the audit log (newest first). */
const UPDATE_ACTIONS = ["containers.update", "pkg.upgrade.finished", "brew.upgrade.finished"] as const;

/** One finished install as a feed row: what was updated, how it went, and the Updates tab it belongs to. */
function updateRow(e: AuditEntry): { title: string; detail: string; icon: ReactNode; to: string } {
  const ok = e.result === "ok";
  const d = (e.details ?? {}) as { image?: string; upgraded?: number; fake?: boolean };
  const count = (verb: string) => (d.upgraded ? `${d.upgraded} package${d.upgraded === 1 ? "" : "s"} ${verb}` : verb[0].toUpperCase() + verb.slice(1));
  const sim = d.fake ? " (simulated)" : "";
  if (e.action === "containers.update")
    return { title: e.target, detail: ok ? `Container updated${d.image ? ` · ${d.image}` : ""}` : "Container update failed", icon: <Boxes />, to: "/updates/containers" };
  if (e.action === "brew.upgrade.finished")
    return { title: "Homebrew", detail: (ok ? count("updated") : "Update failed") + sim, icon: <Beer />, to: "/updates/brew" };
  return { title: "System packages", detail: (ok ? count("updated") : "Update failed") + sim, icon: <PackageCheck />, to: "/updates/system" };
}

const baseName = (p: string) => p.replace(/\/+$/, "").split("/").pop() || p;

/**
 * A top-level feed section: its own panel with a tinted icon and title, so
 * sections stand apart. Children are rows, or SubSections.
 */
function Section({ title, icon, tint, to, children }: { title: string; icon: ReactNode; tint: Tint; to?: string; children: ReactNode }) {
  return (
    <section className="overflow-hidden rounded-lg border border-border/70 bg-surface-2/40">
      <div className="flex items-center gap-2.5 px-3 pb-1 pt-2.5">
        <IconChip tint={tint} className="size-6 rounded-md [&_svg]:size-3.5">
          {icon}
        </IconChip>
        <h3 className="text-ui font-semibold">{title}</h3>
        {to && (
          <Link to={to} className="-my-1.5 ml-auto inline-flex min-h-7 items-center rounded px-1.5 text-xs font-medium text-accent hover:underline">
            View
          </Link>
        )}
      </div>
      <div className="flex flex-col gap-1 pb-2">{children}</div>
    </section>
  );
}

/**
 * Rows of a section, indented under its title with a guide line below the
 * section icon; with a title, a labelled group inside it (Recently watched…).
 */
function SubSection({ title, children }: { title?: string; children: ReactNode }) {
  return (
    <div className="ml-6 border-l border-border/80 pl-2.5">
      {title && <h4 className="px-3 pb-0.5 pt-2 text-2xs font-semibold uppercase tracking-wider text-subtle">{title}</h4>}
      <ul>{children}</ul>
    </div>
  );
}

const rowClass = "flex min-w-0 items-start gap-2.5 px-3 py-1.5";
const linkClass = "transition-colors hover:bg-surface-3/70 focus-visible:bg-surface-3/70 focus-visible:outline-none";

/** A feed row's target: a page in Wargo (to), another site in a new tab (href), or nothing. */
function Target({ to, href, className, children }: { to?: string; href?: string; className: string; children: ReactNode }) {
  if (to)
    return (
      <Link to={to} className={className}>
        {children}
      </Link>
    );
  if (href)
    return (
      <a href={href} target="_blank" rel="noreferrer" className={className}>
        {children}
        <span className="sr-only"> (opens in a new tab)</span>
      </a>
    );
  return <div className={className}>{children}</div>;
}

/** Which media server a row came from; quiet, and only used when several are configured. */
const ProviderTag = ({ id }: { id: string }) => (
  <span className="ml-1.5 rounded border border-border px-1 text-2xs font-medium text-subtle">{providerName(id)}</span>
);

function Row({
  to,
  href,
  icon,
  tone,
  title,
  detail,
  aside,
  tag,
}: {
  to?: string;
  href?: string;
  icon?: ReactNode;
  tone?: "crit" | "warn" | "ok" | "muted";
  title: ReactNode;
  detail?: ReactNode;
  aside?: ReactNode;
  tag?: ReactNode;
}) {
  return (
    <li>
      <Target to={to} href={href} className={cn(rowClass, (to || href) && linkClass)}>
        {icon && (
          <span
            className={cn(
              "mt-0.5 shrink-0 [&_svg]:size-4",
              tone === "crit" ? "text-crit" : tone === "warn" ? "text-warn" : tone === "ok" ? "text-ok" : "text-subtle",
            )}
            aria-hidden="true"
          >
            {icon}
          </span>
        )}
        <span className="min-w-0 flex-1">
          <span className="block truncate text-ui text-fg">
            {title}
            {tag}
          </span>
          {detail && <span className="block truncate text-xs text-muted">{detail}</span>}
        </span>
        {aside && <span className="num shrink-0 pt-0.5 text-xs text-subtle">{aside}</span>}
      </Target>
    </li>
  );
}

/** Small poster from a media server (proxied by Wargo), or an icon when there is none. */
function Poster({ provider, path, fallback }: { provider: string; path?: string; fallback: ReactNode }) {
  // Remember which path failed, so a new poster for the same row gets a fresh try.
  const [failed, setFailed] = useState<string>();
  if (!path || failed === path) return fallback;
  return (
    <img
      src={mediaThumb(provider, path, 64)}
      alt=""
      loading="lazy"
      decoding="async"
      width={20}
      height={30}
      onError={() => setFailed(path)}
      className="h-[30px] w-5 rounded-sm bg-surface-3 object-cover"
    />
  );
}

const mediaIcon = (type: string) => (type === "track" || type === "album" || type === "artist" ? <Music /> : type === "movie" ? <Clapperboard /> : <Tv />);

type Numbered = MediaItem & { parentIndex: number; index: number };
const byEpisode = (a: Numbered, b: Numbered) => a.parentIndex - b.parentIndex || a.index - b.index;

/** First and last episode of an entry by season and number (not watch order); undefined without numbers. */
function episodeRange(episodes: MediaItem[]): [Numbered, Numbered] | undefined {
  const numbered = episodes.filter((e): e is Numbered => e.parentIndex != null && e.index != null).sort(byEpisode);
  return numbered.length ? [numbered[0], numbered[numbered.length - 1]] : undefined;
}

/** Distinct episodes in an entry: rewatching one episode counts once. */
const distinctEpisodes = (episodes: MediaItem[]) => new Set(episodes.map((e) => mediaEpisode(e) || e.key)).size;

function watchedTitle({ item, episodes }: Watched) {
  if (episodes.length < 2) return mediaLabel(item);
  const range = episodeRange(episodes);
  if (!range) return item.grandparentTitle || mediaLabel(item);
  const [first, last] = range;
  if (byEpisode(first, last) === 0) return [item.grandparentTitle, mediaEpisode(first)].filter(Boolean).join(" · ");
  // "S1 E1 to E3" within a season, "S1 E9 to S2 E1" across seasons.
  const to = first.parentIndex === last.parentIndex ? `E${last.index}` : mediaEpisode(last);
  return [item.grandparentTitle, `${mediaEpisode(first)} to ${to}`].filter(Boolean).join(" · ");
}

function watchedDetail({ item: h, episodes }: Watched) {
  const n = distinctEpisodes(episodes);
  const title = h.type === "episode" && h.title && h.title !== h.grandparentTitle ? h.title : "";
  const what = n > 1 ? `${n} episodes` : episodes.length > 1 ? [title, `${episodes.length} plays`].filter(Boolean).join(" · ") : title;
  return [what, h.user ? `watched by ${h.user}` : "watched"].filter(Boolean).join(" · ");
}

export const Feed = memo(function Feed() {
  const { data: caps } = useCapabilities();
  const torrentsOn = !!caps?.transmission?.available;
  const mediaOn = !!caps?.media?.available;

  const torrents = useTorrents({ enabled: torrentsOn, refetchInterval: 60_000 });
  const media = useMediaActivity({ enabled: mediaOn });
  const files = useQuery({
    queryKey: ["audit", "files"],
    queryFn: () => api.get<AuditEntry[]>(`/api/audit${qs({ prefix: "files.", limit: 40 })}`),
    refetchInterval: 60_000,
  });
  const updateLog = useQuery({
    queryKey: ["audit", "updates"],
    // qs() can't repeat a key; the server takes several "action" values.
    queryFn: () => api.get<AuditEntry[]>(`/api/audit?${new URLSearchParams([...UPDATE_ACTIONS.map((a) => ["action", a]), ["limit", "20"]])}`),
    refetchInterval: 60_000,
  });
  const list = torrents.data?.torrents ?? [];
  const twoDays = Date.now() / 1000 - 2 * 86400;
  const finished = list.filter((t) => t.percentDone >= 1 && t.addedDate > twoDays && t.error === 0).slice(0, 3);
  const weekAgo = Date.now() - 7 * 86_400_000;
  const installed = (updateLog.data ?? []).filter((e) => new Date(e.ts).getTime() > weekAgo).slice(0, 5);
  const recentFiles = (files.data ?? []).filter((e) => e.result === "ok" && fileVerb[e.action]).slice(0, 6);
  const mediaData = mediaOn ? media.data : undefined;
  // One section for every media server, its history and additions merged newest first.
  // Configured, not available, so a server that is down does not change the tags.
  const tagged = (caps?.media?.configured ?? []).length > 1;
  const watched = groupWatched(newestFirst(mediaData?.history ?? [])).slice(0, 3);
  const added = newestFirst(mediaData?.recent ?? []).slice(0, 4);
  const hasMedia = watched.length > 0 || added.length > 0;
  const tagOf = (item: MediaItem) => (tagged ? <ProviderTag id={item.provider} /> : undefined);
  const linkOf = (item: MediaItem) => mediaData?.webUrls?.[item.provider];

  const sources: [string, UseQueryResult][] = [
    ["Updates", updateLog],
    ["Downloads", torrents],
    ["Recent files", files],
  ];
  // isLoading is false for disabled queries, so this waits only for what can load.
  // Media servers are left out: a slow server should not hold the whole feed, so its
  // section simply appears once its data arrives.
  const loading = sources.some(([, q]) => q.isLoading);
  const failed = [...new Set(sources.filter(([, q]) => q.isError).map(([name]) => name))];
  // A disabled query keeps its last isError, so media counts only while it is on.
  if (mediaOn) {
    if (media.isError) failed.push(...(caps?.media?.providers ?? []).map(providerName));
    // A partial answer (a section of one server failed) still counts as a failure of that server.
    else for (const id of new Set(Object.keys(mediaData?.errors ?? {}).map((k) => k.split(".")[0]))) failed.push(providerName(id));
  }
  const quiet =
    !finished.length &&
    !installed.length &&
    !hasMedia &&
    !recentFiles.length &&
    // Media still loading: don't call it quiet before its section can show.
    !(mediaOn && media.isLoading);

  return (
    <Card className="flex h-full min-h-0 flex-col">
      <CardHeader
        title="Activity"
        icon={<Sparkles />}
        tint="iris"
      />
      <div className="flex-1">
        {loading ? (
          <div className="space-y-2 p-4">
            {Array.from({ length: 5 }, (_, i) => (
              <Skeleton key={i} className="h-10" />
            ))}
          </div>
        ) : quiet && !failed.length ? (
          <div className="flex flex-col items-center gap-2 px-6 py-12 text-center">
            <CheckCircle2 className="size-7 text-ok" aria-hidden="true" />
            <p className="font-medium">All quiet</p>
            <p className="text-sm text-muted">Nothing needs your attention right now.</p>
          </div>
        ) : (
          <div className="flex flex-col gap-2.5 p-3">
            {hasMedia && (
              <Section title="Media" icon={<Clapperboard />} tint="butter">
                {watched.length > 0 && (
                  <SubSection title="Recently watched">
                    {watched.map((w) => (
                      <Row
                        key={`${w.item.key}-${w.item.at}`}
                        href={linkOf(w.item)}
                        icon={<Poster provider={w.item.provider} path={w.item.thumb} fallback={mediaIcon(w.item.type)} />}
                        title={watchedTitle(w)}
                        tag={tagOf(w.item)}
                        detail={watchedDetail(w)}
                        aside={ago(w.item.at * 1000)}
                      />
                    ))}
                  </SubSection>
                )}
                {added.length > 0 && (
                  <SubSection title="Recently added">
                    {added.map((r) => (
                      <Row
                        key={`${r.key}-${r.at}`}
                        href={linkOf(r)}
                        icon={<Poster provider={r.provider} path={r.thumb} fallback={mediaIcon(r.type)} />}
                        title={mediaLabel(r)}
                        tag={tagOf(r)}
                        detail={addedDetail(r)}
                        aside={ago(r.at * 1000)}
                      />
                    ))}
                  </SubSection>
                )}
              </Section>
            )}
            {installed.length > 0 && (
              <Section title="Updates" icon={<PackageCheck />} tint="mint" to="/updates">
                <SubSection>
                  {installed.map((e) => {
                    const r = updateRow(e);
                    const ok = e.result === "ok";
                    return <Row key={e.id} to={r.to} icon={ok ? r.icon : <CircleAlert />} tone={ok ? "ok" : "crit"} title={r.title} detail={r.detail} aside={ago(e.ts)} />;
                  })}
                </SubSection>
              </Section>
            )}
            {finished.length > 0 && (
              <Section title="Downloads" icon={<ArrowDownToLine />} tint="sky" to="/torrents?tab=downloads">
                <SubSection>
                  {finished.map((t) => (
                    <Row key={t.id} to="/torrents?tab=downloads" icon={<CheckCircle2 />} tone="ok" title={t.name} detail="Downloaded" aside={`Added ${ago(t.addedDate * 1000)}`} />
                  ))}
                </SubSection>
              </Section>
            )}
            {recentFiles.length > 0 && (
              <Section title="Recent files" icon={<FilePen />} tint="iris" to="/files">
                <SubSection>
                  {recentFiles.map((e) => {
                    const [verb, icon] = fileVerb[e.action];
                    return <Row key={e.id} to="/files" icon={icon} title={baseName(e.target)} detail={`${verb} · ${e.target}`} aside={ago(e.ts)} />;
                  })}
                </SubSection>
              </Section>
            )}
            {failed.length > 0 && (
              <p className="flex items-center gap-2 px-1 py-1 text-xs text-muted">
                <CircleAlert className="size-3.5 shrink-0 text-warn" aria-hidden="true" />
                Couldn't load: {failed.join(", ")}
              </p>
            )}
          </div>
        )}
      </div>
    </Card>
  );
});
