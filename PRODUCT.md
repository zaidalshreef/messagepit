# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Developers and QA teams using local or shared environments to build and test application messaging workflows. System administrators manage local accounts, access and approved AI providers.

## Product Purpose

MIM DevLab captures, inspects, searches and tests email, SMS and webhook activity without sending test messages to real recipients. It should work locally, in standalone mode and through GitLab CI, while shared users see only authorized projects and environments.

## Operating Context

Users move between groups, projects and environments, inspect captured messages, exercise failure scenarios, retrieve verification codes and use scoped credentials in application tests. AI summaries are optional and explicitly requested for a selected record.

## Capabilities and Constraints

- Keep local username/password authentication; do not introduce SSO.
- Preserve explicit project grants and environment-scoped service credentials.
- Retain existing standalone Mailpit-compatible workflows where supported.
- Keep the existing Vue application and its operational behavior while improving the interface.
- Administrators approve AI providers and models; users choose an approved model before requesting assistance.
- Target English and Arabic, right-to-left layouts, keyboard access and responsive screens. Full Arabic localization and RTL support are still open work; loading an Arabic font does not establish either capability.
- Broader developer and QA integrations are a future direction; do not present unsupported capabilities as available.

## Brand Commitments

Use the Ministry of Industry and Mineral Resources' official brand identity and public website as the visual reference, as requested by the user. The user selected the name MIM DevLab and later requested a new logo; use the original DevLab product mark with the MIM-inspired plum and cyan palette. The mark is a product identity, not the ministry's official emblem. The existing ministry logo asset remains in the repository. Do not claim formal brand approval without an official review.

## Evidence on Hand

The repository contains real UI copy and application flows, the MIM logo at `server/ui/mim-logo.png`, and the platform plan at `tasks/plan.md`. Use synthetic data for demonstration and testing.

## Product Principles

- Keep the current project and environment visible during operational tasks.
- Make authorization and data disclosure clear at the moment they matter.
- Prioritize fast inspection and useful test feedback over decoration.
- Preserve existing capabilities and distinguish implemented features from future ideas.

## Accessibility & Inclusion

Design for keyboard, screen readers, readable contrast, responsive layouts and English/Arabic content including RTL.
