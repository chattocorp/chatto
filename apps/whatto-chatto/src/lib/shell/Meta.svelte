<script lang="ts">
  // The title, the description, and the link preview data of a page. A chat
  // app or a social network reads the Open Graph tags to show a preview of a
  // link to the page. All pages use the same preview image.
  import { page } from '$app/state';
  import { ORIGIN, SITE } from '$lib/site';

  let {
    title,
    description,
    article = false,
    full = false
  }: {
    /** The title of the page, without the name of the site. */
    title: string;
    description: string;
    /** True for a page that is one text, such as a chapter or a record. */
    article?: boolean;
    /** True when `title` is the complete title and gets no site name. */
    full?: boolean;
  } = $props();

  const fullTitle = $derived(full ? title : `${title} · ${SITE}`);
  // The build does not know the public address, so the address is a constant.
  const url = $derived(`${ORIGIN}${page.url.pathname === '/' ? '/' : page.url.pathname}`);
</script>

<svelte:head>
  <title>{fullTitle}</title>
  <meta name="description" content={description} />
  <link rel="canonical" href={url} />
  <meta property="og:site_name" content={SITE} />
  <meta property="og:type" content={article ? 'article' : 'website'} />
  <meta property="og:title" content={title} />
  <meta property="og:description" content={description} />
  <meta property="og:url" content={url} />
  <meta property="og:image" content="{ORIGIN}/og.png" />
  <meta property="og:image:width" content="1200" />
  <meta property="og:image:height" content="630" />
  <meta property="og:image:alt" content="Whatto Chatto? How Chatto works, and why." />
  <meta name="twitter:card" content="summary_large_image" />
</svelte:head>
