const DOCS_INDEX = "https://docs.balena.io/reference/api/resources.md";
const PAGE_LINK = /\]\((https:\/\/docs\.balena\.io\/reference\/api\/resources\/[A-Za-z0-9_-]+)\.md\)/g;
const ENDPOINT = /\/v[0-9]+\/([a-z0-9_]+)/g;
const TIMEOUT_MS = 30_000;

// pageUrls returns the resource pages that the Markdown index of the API reference links to, without ".md".
export function pageUrls(index: string): string[] {
  return [...new Set([...index.matchAll(PAGE_LINK)].map((m) => m[1]))];
}

// endpoints counts the calls of a page to each API resource.
function endpoints(page: string): Map<string, number> {
  const counts = new Map<string, number>();
  for (const m of page.matchAll(ENDPOINT)) {
    counts.set(m[1], (counts.get(m[1]) ?? 0) + 1);
  }
  return counts;
}

// endpoint returns the API resource that a page calls most often. The first one wins a tie.
export function endpoint(page: string): string | undefined {
  let best: string | undefined;
  let most = 0;
  for (const [name, n] of endpoints(page)) {
    if (n > most) {
      [best, most] = [name, n];
    }
  }
  return best;
}

// assign maps each API resource to one page. A page named after a resource belongs to it. Each other resource gets
// the page that calls it most, out of the pages that call it more than other resources and belong to no resource.
export function assign(pages: { url: string; text: string }[]): Map<string, string> {
  const docs = new Map<string, string>();
  const owned = new Set<string>();
  for (const { url, text } of pages) {
    const slug = url.slice(url.lastIndexOf("/") + 1);
    if (endpoints(text).has(slug) && !docs.has(slug)) {
      docs.set(slug, url);
      owned.add(url);
    }
  }
  const best = new Map<string, number>();
  for (const { url, text } of pages) {
    const name = endpoint(text);
    if (!name || owned.has(url) || (docs.has(name) && !best.has(name))) {
      continue;
    }
    const n = endpoints(text).get(name) ?? 0;
    if (n > (best.get(name) ?? 0)) {
      docs.set(name, url);
      best.set(name, n);
    }
  }
  return docs;
}

async function get(url: string): Promise<string> {
  const response = await fetch(url, { signal: AbortSignal.timeout(TIMEOUT_MS) });
  if (!response.ok) {
    throw new Error(`GET ${url}: ${String(response.status)}`);
  }
  return response.text();
}

// fetchDocs maps each API resource to its page in the Balena API reference.
export async function fetchDocs(): Promise<Map<string, string>> {
  const urls = pageUrls(await get(DOCS_INDEX));
  const pages = await Promise.all(urls.map((url) => get(`${url}.md`)));
  const docs = assign(urls.map((url, i) => ({ url, text: pages[i] })));
  if (docs.size === 0) {
    throw new Error(`${DOCS_INDEX} links to no page that names an API resource`);
  }
  return docs;
}
