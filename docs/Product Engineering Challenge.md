---
type: brief
created: 2026-12-14
project: "[[reltix-case-study]]"
tags: []
---
_RELTIX Candidate brief_

## From business objective to working software

Product engineering combines understanding a problem, deciding what is worth building, and taking responsibility for how it works. This challenge gives you an opportunity to demonstrate all three.

The challenge has two connected parts:

1. **Define an approach:** Turn an ambiguous business objective into a product strategy and an executable technical plan.
2. **Build a meaningful slice:** Design and implement a part of your plan that you choose using your preferred AI-assisted workflow, then explain and defend your decisions.

We care about your reasoning, engineering judgment, and ownership of the result. A focused, reliable implementation with clear trade-offs is a strong submission. Visual polish and feature count carry less weight than whether the work solves a useful problem and behaves correctly.

You have one week to complete the challenge. How you divide your time between the two parts and how long you spend working on them is up to you. We will then meet for a 60-minute walkthrough and discussion covering your plan and implementation.

## The scenario

Relia is a fictional B2B SaaS company building property management software. Its platform helps property managers manage properties, tenants, maintenance requests, documents, and communications.

Property managers spend significant time responding to repetitive tenant inquiries. This creates operational overhead and slows response times.

### Business objective

==🔴Reduce the average time property managers spend handling tenant inquiries by 30%.==

The brief does not provide a baseline or a precise definition of this metric. Explain how you would define and measure it, which data you would need, and how you would check that improvements do not come at the expense of tenant outcomes.

### Proposed initiative

Build a tenant self-service experience that enables tenants to manage common requests, track maintenance issues, and access relevant information independently.

Treat this initiative as a hypothesis. You may narrow, refine, or challenge it if you can explain how your alternative better supports the business objective.

### Constraints

- **Team:** 4 engineers, 1 product manager, 1 designer.
- **Technology:** React, Go, PostgreSQL.
- **Existing capabilities:** Property management, tenant records, maintenance cases, document management.
- **Current limitation:** No tenant-facing application.

This is a fictional case. You will not have access to real customers, production systems, or internal business data. Clearly distinguish facts in this brief, assumptions you make, and evidence you would gather in a real setting. You do not need to invent research findings or contact real customers.

---

## Part 1 - Product strategy and execution plan

Prepare a **20-minute presentation**, followed by a **30-minute discussion**. Slides, a written document, and lightweight diagrams are all welcome.

Prioritize the decisions that matter most. Brief notes and explicit unknowns are preferable to a comprehensive specification.

### 1. Understand the problem

Identify the users, their likely needs, and the inquiry types you would investigate first. Explain the assumptions that could most affect your approach and how you would test them.

You may reference relevant products or patterns, but external research is optional. We are interested in how you decide what to learn and how those findings would change your plan.

### 2. Choose a product approach

Describe the smallest useful initial release and why you expect it to reduce property managers' workload. Explain what you would defer, the alternatives you considered, and the trade-offs behind your choice.

Define how you would establish a baseline, measure adoption and impact, and decide whether to continue, change direction, or stop. Connect the initial release to the business objective.

### 3. Organize delivery

Break the initiative into projects or workstreams that the team can execute. Show dependencies, milestones, major risks, and how engineers, the product manager, and the designer would collaborate.

Make the plan concrete enough to reveal sequencing and ownership. We do not expect a detailed ticket backlog or precise estimates unsupported by discovery.

### 4. Develop a technical plan

Choose one or two important workstreams and go deeper. Cover the relevant system boundaries, data model, interfaces, access controls, failure cases, testing, and rollout considerations.

Explain how the proposed work fits with the existing platform, and identify integration assumptions. Include enough implementation detail for another engineer to understand how to begin and what successful delivery means.

Finally, nominate a small end-to-end slice that you could implement in Part 2. Describe its user value, boundaries, and acceptance criteria.

### What to bring

Bring your presentation or document, including any diagrams you use. Make assumptions and open questions easy to find. There is no required template or slide count.

---

## Part 2 - Engineering with AI

Based on your Part 1 plan, choose a focused part to design and implement. Decide what you can meaningfully deliver and explain why you chose it. Define its scope, acceptance criteria, integration assumptions, and any shortcuts you take. You own these decisions and may revise your original design as you learn during implementation.

Document any unfinished work. We assess your priorities, engineering decisions, and the quality of the evidence you provide.

### Build a working feature

Implement a meaningful user flow in React, Go, and PostgreSQL. Depending on your plan, this might involve submitting and tracking a maintenance request, retrieving relevant tenant documents, or another workflow you can justify.

Your submission should demonstrate engineering beyond a visual prototype. Include working application behavior and persistence, with validation, failure handling, access boundaries, and tests appropriate to the chosen scope.

Use synthetic data. You may simulate existing platform integrations and use seeded identities in place of a full authentication system, provided you make those boundaries explicit. Where tenant-specific data is involved, demonstrate that a user cannot access another tenant's data. You are not expected to build the entire platform, deploy to production, or complete production identity infrastructure.

### Use AI deliberately

Use your preferred AI tools as part of implementation. Establish conventions and constraints that help those tools produce work you can maintain, and decide how you will review and verify their output.

You remain responsible for the submitted code. Be prepared to explain its behavior, identify weaknesses, and describe where you accepted, revised, or rejected AI suggestions.

Include a short account of your workflow and a few useful examples of instructions, corrections, or verification steps. Full chat histories are not required. Remove credentials, personal information, and unrelated material from anything you share. No specific paid tool is required; let us know before starting if tool access is a constraint.

---

## What to submit

- Source code for the chosen slice, with any migrations and synthetic seed data needed to run it.
- A README with setup instructions, required configuration, how to run the application and tests, and any simulated integrations.
- Brief engineering notes explaining key decisions, deviations from your Part 1 plan, known limitations, and the next work you would prioritize.
- A short AI workflow note describing how you directed, reviewed, and verified AI-assisted work.

These notes may all live in the README. A public repository and hosted deployment are not required.

## The walkthrough

During the walkthrough and discussion, we will:

- Review your product strategy, execution plan, and key decisions.
- Review your demonstration of the user flow and its limitations.
- Inspect the implementation, tests, and engineering trade-offs together.
- Discuss your AI workflow and how you would respond to a changed requirement or failure scenario.
- Reflect on the work and answer your questions.

There is no additional surprise implementation task. We may ask you to trace behavior through the code or explain how you would change it.

## How we assess the challenge

- **Product thinking:** Connect user needs and scope to the business objective.
- **Handling ambiguity:** State assumptions, ask useful questions, and account for uncertainty.
- **Technical judgment:** Make sound design decisions and explain trade-offs, data boundaries, and failure cases.
- **Execution planning:** Define realistic sequencing, dependencies, and actionable work.
- **Engineering quality:** Deliver working, maintainable code and verify acceptance criteria.
- **AI workflow and ownership:** Direct, review, explain, and verify AI-assisted work.
- **Collaboration and communication:** Explain decisions clearly and respond thoughtfully to feedback.

There is no single correct solution. You can demonstrate strong judgment through a simple design, a well-chosen omission, or a justified change of direction. Be candid about uncertainty and unfinished work.