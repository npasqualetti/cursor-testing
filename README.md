# Nicholas Pasqualetti

Personal site for recruiters, hiring managers, and anyone parsing a resume.

This is a static HTML, CSS, and JavaScript site. There is no build step.

## Preview locally

Open `index.html` in a browser, or serve the folder:

```bash
python3 -m http.server 8080
```

Then visit http://localhost:8080

## Contents

| File | Purpose |
| --- | --- |
| `index.html` | The site. Semantic HTML plus JSON-LD Person schema. |
| `styles.css` | Cursor/Claude-inspired cream canvas, orange CTAs, hairline cards. |
| `script.js` | Mobile nav, copy email, print, and section highlighting. |
| `resume.json` | [JSON Resume](https://jsonresume.org/) for ATS and scrapers. |
| `resume.txt` | Plain-text resume. |
| `llms.txt` | Short machine-readable summary. |
| `assets/nicholas-pasqualetti-resume.pdf` | Downloadable PDF. |

## Publish

GitHub Pages, Netlify, Cloudflare Pages, or Vercel all work. Point the host at this folder.

If you use a custom domain, update the canonical URL in `index.html`, `robots.txt`, `sitemap.xml`, and `resume.json`.
