# Content format

Each review is one Markdown file in `content/reviews/`.
The file name (without `.md`) is the URL slug:
`content/reviews/battlefield-3-campaign.md` → `/reviews/battlefield-3-campaign/`.

Slugs use lowercase letters, digits and hyphens only.

## Structure

A YAML frontmatter block between `---` lines, followed by the review body in Markdown.

    ---
    title: "Battlefield 3 Campaign Review"
    game: "Battlefield 3"
    platforms: [PC]
    score: 6.5
    verdict: "Gorgeous and loud, but the campaign is a corridor of QTEs."
    status: draft
    date: 2026-12-15
    ---

    Review text in Markdown...

The admin's Save writes exactly this layout (every field, in the order of the table below,
strings in double quotes), so files written by hand and by the admin look the same.

## Fields

| Field       | Type            | Required | Rules                                  |
|-------------|-----------------|----------|----------------------------------------|
| `title`     | string          | yes      | non-empty                              |
| `subtitle`  | string          | no       | one sentence                           |
| `game`      | string          | yes      | non-empty                              |
| `platforms` | list of strings | yes      | at least one                           |
| `score`     | number          | yes      | 0–10, at most one decimal              |
| `verdict`   | string          | yes      | 1–3 sentences                          |
| `pros`      | list of strings | no       |                                        |
| `cons`      | list of strings | no       |                                        |
| `hero`      | string          | no       | path to the hero image                 |
| `youtube`   | string          | no       | video ID only, not the full URL        |
| `status`    | string          | yes      | `draft` or `published`                 |
| `date`      | date            | yes      | `YYYY-MM-DD`; publish date, sorts list |

## Score labels

| Score  | Label       |
|--------|-------------|
| 10     | Masterpiece |
| 9–9.9  | Amazing     |
| 8–8.9  | Great       |
| 7–7.9  | Good        |
| 6–6.9  | Okay        |
| 5–5.9  | Mediocre    |
| 4–4.9  | Bad         |
| 3–3.9  | Awful       |
| 2–2.9  | Painful     |
| 1–1.9  | Unbearable  |
| 0–0.9  | Disaster    |

## Publishing rules

- Only `status: published` reviews appear on the public site.
- Drafts are visible in the local preview.
- An invalid file fails the build with a clear error naming the file.

## About box

`content/about.md` feeds the short author box shown under every review.

| Field    | Type                  | Required | Rules                                  |
|----------|-----------------------|----------|----------------------------------------|
| `avatar` | string                | no       | path to image                          |
| `links`  | list of `{name, url}` | no       | `url` must be absolute (`https://...`) |
| body     | Markdown              | yes      | 2–4 sentences, shown in the box        |