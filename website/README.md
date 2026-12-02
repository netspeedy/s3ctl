# s3ctl website

This folder is the source of the s3ctl documentation site,
<https://netspeedy.github.io/s3ctl/>, built with Astro and Starlight. The pages are
Markdown and MDX in `src/content/docs`, and many of them use components that only
render on the site, so read the docs there rather than here. The files in the
repository's [`docs/`](../docs/) folder are pointers to the site.

The sidebar groups, their colours and icons, and which header tab shows which group
are defined in `src/lib/sections.ts` and matched to the sidebar in
`astro.config.mjs` by label.

The components and styles are the same in every netspeedy docs site and use the
`ns-` prefix. What's particular to s3ctl, such as its name, description, links and
footer columns, is in `src/lib/site.ts`.

## Working on it

You need the Node version in `engines` in `package.json`, or newer. Run these from
the repository root:

```bash
make website-install   # npm ci, from package-lock.json
make website-dev       # local server with live reload
make website-build     # production build into website/dist/
make website-check     # every page, the search index, icons, share card and internal links
make website-test      # the theme, header, version menu and an archived line in headless Chrome
make website-capture   # desktop and phone screenshots in both themes into website/.captures/
```

`make website-check` reads `website/dist`, so it always runs after the build.
Search only works in a build, because Pagefind indexes the finished pages.

## Versioned docs

Only the latest release line's pages live here. Older lines stay online under their
own path, such as `/s3ctl/v0.8/`, so never copy pages into per-version folders, and
keep page links root-relative (`/s3ctl/...`) so the older lines' builds can rewrite
them.
