---
title: XSS Attempt
summary: Compiler must omit raw HTML
date: 2026-09-01
tags: [security]
locale: en
---
Safe paragraph.

<script>alert("xss")</script>

[click](javascript:alert(1))
