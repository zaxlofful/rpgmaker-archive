# AGENTS

This repository includes both discovery and submission agents.

- Discovery agent: Go crawler that discovers and classifies XenForo URLs.
- Submission agent: Python submitter that computes pending URLs and archives with WaybackPy.
- Reporting agent: Python/Go status reporters for progress visualization.

Operational rule: discovery never submits to Internet Archive, submission never crawls forum pages.
