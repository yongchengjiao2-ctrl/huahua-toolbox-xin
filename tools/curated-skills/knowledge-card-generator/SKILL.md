---
name: knowledge-card-generator
description: Turn GitHub repositories, articles, videos, Xiaohongshu/Rednote posts, WeChat public-account articles, PDFs, screenshots, transcripts, or pasted long-form content into one or more Chinese PNG knowledge cards using Codex image generation. Use when the user asks to understand external content and generate visual knowledge cards, carousel cards, structured learning cards, one-page summaries, infographic cards, or cards matching the provided reference image style.
---

# Knowledge Card Generator

## Purpose

Use this skill to convert messy source material into clear, visual Chinese PNG knowledge cards. The output should not be a plain summary: it should be a distilled knowledge product with a strong title, explicit logic, reusable frameworks, and polished card-ready copy rendered directly through Codex image generation.

Default to simplified Chinese unless the user requests another language.

## Workflow

1. Acquire the source.
   - For URLs, browse or use available platform tools. Verify current content when the source may change.
   - For GitHub links, inspect README, docs, examples, issues/releases only as needed.
   - For videos, use transcript, captions, metadata, user-provided notes, or reliable page text. If video content is inaccessible, ask the user for transcript or permission to work from visible metadata.
   - For Xiaohongshu/WeChat/public pages that block extraction, use browser/Chrome tools when available; otherwise ask for pasted text or screenshots.
   - Keep source attribution. Do not invent claims that are absent from the source.
2. Extract meaning.
   - Identify the core claim, target audience, problem, solution, mechanism, examples, data/evidence, caveats, and actionable takeaway.
   - Separate "what the source says" from inferred interpretation.
   - Prefer a small number of high-signal cards over many thin cards.
3. Plan the visual artifact.
   - Prefer one integrated long infographic when the user asks for "一张图", "长图", "知识卡片", or provides a reference like `assets/reference-knowledge-card.jpg`.
   - Use multiple carousel cards only when the user explicitly asks for multiple cards or the content is too dense for one readable image.
   - For one integrated card, build a visual argument: messy input/problem -> skill/method processor -> structured output/result -> bottom value conclusion.
   - Choose modules such as cover, source/value proof, method engine, process chain, comparison, case, checklist, safety boundary, action guide, conclusion.
4. Write card-ready content.
   - Use short, forceful headings; avoid paragraph-heavy copy.
   - Convert prose into labels, numbered steps, contrast pairs, flow lines, and concise takeaways.
   - Keep each card centered on one idea.
5. Render and deliver images.
   - Use Codex image generation directly for the final visual artifact.
   - Deliver PNG only. Do not generate or deliver HTML, CSS, Canvas, SVG, PDF, JSON card data, or browser screenshots as a substitute.
   - If an internal outline is useful, keep it in reasoning only and convert it into a concise image-generation prompt.
   - Keep visible Chinese text short enough for image generation: large headings, compact labels, and short body lines.
   - After generation, provide the PNG result. If text fidelity is imperfect, regenerate with shorter copy rather than switching to HTML.

## Required References

Read `references/card-style.md` before designing cards or rendering a card set.

Read `references/source-ingestion.md` when working from URLs, videos, GitHub repositories, Xiaohongshu, WeChat public-account articles, or partially blocked sources.

## Image Prompt Shape

When generating a card, write one compact image prompt like:

```text
Create a 1080x1440 vertical Chinese knowledge card as a polished infographic.
Style: warm off-white background, dark ink title, saturated blue/green accents, clean panels, soft shadows.
Badge: 核心框架
Title: 先筛选再吸引
Subtitle: 把散乱材料变成可执行策略引擎
Diagram: left messy inputs -> center method processor -> right structured outputs.
Visible labels: ...
Bottom takeaway: ...
Output: PNG only.
```

## Quality Bar

Before finalizing, check:

- Does every card express one clear idea?
- Is the card set based on source understanding rather than surface extraction?
- Are claims, data, and examples traceable to the source or clearly labeled as interpretation?
- Is the visual hierarchy close to the reference: badge, large title, subtitle, structured blocks, and a bottom takeaway?
- Is text short enough to fit on a vertical mobile card?
- Is the final artifact a PNG generated through Codex image generation, with no HTML or renderer output?
- Did you note any blocked source limitations?

---
## 附：核心执行规范 (card-style.md)

# Knowledge Card Visual Style

Use this reference for cards inspired by `assets/reference-knowledge-card.jpg`.

## Image Spec

- Default ratio: vertical 3:4, ideal size 1080 x 1440 px.
- Final output must be PNG generated through Codex image generation.
- Background: warm off-white, not pure white.
- Layout: generous margins, strong top title, structured middle content, small bottom takeaway strip.
- Border radius: 14-24 px for large panels, 8-12 px for small blocks.
- Shadows: soft and shallow; avoid glossy, dark, or heavy shadows.

## Visual Language

- Top badge: rounded pill in saturated blue/purple/green, e.g. "第 1 张", "GitHub 项目拆解", "核心框架".
- Main title: very large, bold, dark navy/black; 8-14 Chinese characters works best.
- Subtitle: one or two centered lines explaining the value or core judgment.
- Middle area: structured diagram, not free-form text. Prefer one of:
  - three-column transformation: input -> method -> output
  - vertical numbered process
  - comparison table
  - concept map with 3-5 blocks
  - checklist with icons
- Bottom area: one compact conclusion strip with an icon and a memorable sentence.

## Reference Image Anatomy

The reference image works because it is an infographic, not a grid of summary cards. Recreate this logic before styling:

1. **Title claim**: a concrete skill/value name, not a generic label.
2. **Subtitle judgment**: explain the core contradiction in one sentence.
3. **Three-part transformation**:
   - Left: messy inputs or scattered materials, shown as small floating notes.
   - Center: the skill/method as a "processor" that performs 2-4 explicit operations.
   - Right: clean output structure, preferably a numbered vertical chain.
4. **Directional arrows**: make the reader feel the material is being transformed.
5. **Bottom cognition strip**: summarize before/after value, e.g. chaos -> structure -> impact.
6. **Final mantra strip**: one memorable method sentence.

When creating a one-image knowledge card, use this structure by default unless another layout better expresses the source.

## Layout Priority

Prefer this hierarchy:

1. Big title and subtitle
2. Central transformation diagram
3. Supporting proof/value strip
4. Final takeaway

Avoid making all modules equal. The reference image is clear because the reader can scan it in this order: title -> contradiction -> transformation -> result -> principle.

## Color

Default palette:

- Ink: `#090E24`
- Muted text: `#566070`
- Background: `#FBFAF4`
- Panel: `#FFFFFF`
- Blue: `#1769D2`
- Purple: `#5B48D6`
- Green: `#36A77B`
- Orange: `#F59B23`
- Red: `#D94A4A`

Do not make the card a single-color wash. Use one primary accent and one secondary accent.

## Copy Rules

- Title: state the knowledge point, not a vague topic.
- Subtitle: say why this matters.
- Block labels: use 2-5 characters where possible, such as "痛点", "案例", "观点", "数据", "结论".
- Body text: keep each block under 28 Chinese characters when possible.
- Bottom takeaway: one sentence, 18-36 Chinese characters.

## Card Set Patterns

For 1 card:

1. Prefer a one-page transformation infographic: problem/material -> method/skill -> structured result -> bottom value/takeaway.

For 3 cards:

1. Cover / core judgment
2. Framework / method
3. Action guide / conclusion

For 5 cards:

1. What happened / what this is
2. Why it matters
3. Core mechanism
4. Example or contrast
5. How to use it

For GitHub projects:

1. Project in one sentence
2. Who should use it
3. Architecture / workflow
4. Key features
5. Quick start
6. Risks / limitations / alternatives

## Design Constraints

- Use Codex image generation directly. Do not create HTML, CSS, canvas-based renders, SVG, PDF, JSON card data, or browser screenshots for the final card.
- Deliver PNG only.
- Avoid long paragraphs.
- Avoid tiny screenshots unless the user specifically wants source evidence on the card.
- Avoid decorative gradients and random blobs.
- Avoid putting cards inside cards. Use panels and blocks purposefully.
- If there are many items, split them into multiple cards.
- Avoid treating JSON or raw card data as the deliverable. The deliverable should be a PNG image.
- Do not merely list features; show how the skill changes the input into a better output.

---
## 附：核心执行规范 (source-ingestion.md)

# Source Ingestion Guide

Use this guide when turning external content into knowledge cards.

## General Rules

- Browse current URLs instead of relying on memory.
- Capture title, author/source, publish date when visible, URL, and access time for attribution.
- Prefer primary source pages over reposts.
- Keep direct quotes short. Paraphrase most content.
- Mark uncertainty when a platform blocks full extraction.

## GitHub

Inspect in this order:

1. README and repository description
2. docs/examples/tutorials
3. package metadata or main entry files
4. releases/issues only when recency, maturity, or limitations matter

Card focus: what it solves, who it is for, install/use path, architecture, differentiators, limitations.

## Articles and Public Pages

Extract:

- thesis
- structure
- key arguments
- examples/data
- useful terms
- conclusion/action

If the article is long, build cards from the argument structure rather than summarizing each section mechanically.

## Videos

Prefer transcript/captions. If unavailable, use title, description, chapter markers, comments only as weak signals and ask for transcript/screenshots for accuracy.

Card focus: main lesson, framework, steps, examples, "what to do next".

## Xiaohongshu / WeChat Public Account

These sources may require browser access, login, or pasted content.

If extraction works, preserve the post's structure but rewrite into clean knowledge cards.

If extraction is blocked, ask for one of:

- copied text
- screenshots
- share-page text
- video transcript

Do not pretend to have read blocked content.

## Multi-Source Inputs

When given several links, cluster by theme first, then make:

- one synthesis cover card
- one card per major theme
- one final action/checklist card

Mention source conflicts when important.
