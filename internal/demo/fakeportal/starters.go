package fakeportal

// What the Developer type's kit says a conversation starts with: its
// portal/welcome.md and portal/cards.yaml, in the agent settings repository's
// format (every kind of card is here: plain, one value, a form with a choice,
// a file and an optional field, and fields that pick from a list: one whose
// pick fills another field, and one whose list depends on another field).

const demoWelcome = `👋 I work with code, pull requests, and tests.

Give me a repository, a pull request, or a failing test and I'll dig in. I'll ask
rather than guess when a request leaves something open.
`

const demoCards = `# Starter prompts shown when a chat has no messages yet.
cards:
  - title: Review a pull request
    description: High-signal review feedback on an open pull request.
    icon: git-pull-request
    input:
      label: Pull request
      placeholder: https://github.com/org/repo/pull/123
      source: github.pull_requests
    prompt: |
      Review the pull request at {{input}}.
      Focus on correctness first, then on anything that will be hard to maintain.

  - title: Explain a failing build
    description: Diagnose a broken CI run and suggest the fix.
    icon: triangle-alert
    input:
      label: Build or job URL
      placeholder: https://jenkins.example.com/job/my-job/42
      source: ci.failed_builds
    prompt: |
      Investigate the failing build at {{input}}.
      Tell me the root cause and the smallest change that fixes it.

  - title: Troubleshoot a service
    description: Read-only root cause from the cluster, events, logs, and AWS evidence.
    icon: stethoscope
    input:
      label: Service and environment
      placeholder: payments-api in cps-dev
    prompt: |
      Troubleshoot {{input}}. Stay read-only.
    fields:
      - name: service
        label: Service
        placeholder: payments-api
      - name: environment
        label: Environment
        placeholder: cps-dev
        source: aws.accounts
      - name: symptom
        label: What is wrong
        type: textarea
        placeholder: Pods restart every few minutes since this morning
        required: false
    template: |
      Troubleshoot {{service}} in {{environment}}.
      What was reported: {{symptom}}
      Stay read-only: check the running version, pod state, events, and logs, then report the most likely cause.

  - title: Search service logs
    description: A bounded log search summarized into first error, count, and signatures.
    icon: scroll-text
    prompt: Search the logs for {{input}}.
    input:
      label: Service and time window
    fields:
      - name: service
        label: Service
        placeholder: payments-api
      - name: window
        label: Time window
        type: choice
        options: [the last hour, the last 2 hours, the last 24 hours]
        default: the last hour
    template: Search the logs for {{service}} over {{window}}.

  - title: Check test results
    description: Read a test report and say what failed and why.
    icon: clipboard-check
    fields:
      - name: report
        label: Test report
        type: file
        accept: [".xml", ".html"]
      - name: focus
        label: What to look at
        required: false
    template: |
      Read the attached test report and say what failed and why.
      Look at: {{focus}}

  - title: Draw a diagram
    description: A Mermaid diagram you can paste into a README.
    icon: workflow
    input:
      label: What to draw
      placeholder: The release process
      multiline: true
    prompt: Draw {{input}} as a Mermaid diagram.

  - title: Open a pull request
    description: Raise a PR from one of your recent branches.
    icon: git-branch
    fields:
      - name: branch
        label: Branch
        placeholder: org/repo and branch
        source: github.branches
      # Filled with the repository's default branch when a branch is picked.
      - name: base
        label: Merge into
        placeholder: The repository's default branch
        required: false
    template: |
      Open a pull request for {{branch}}.
      Merge it into {{base}}.

  - title: Explain unfamiliar code
    description: How a file or subsystem actually works.
    icon: search
    fields:
      - name: repo
        label: Repository
        placeholder: org/repo
        source: github.repos
      - name: path
        label: File or folder
        placeholder: src/payments/client.py
        source: github.paths
        params:
          repo: "{{repo}}"
    template: Explain how {{path}} in the repository {{repo}} works.

  - title: What changed this week
    description: The commits and pull requests of the last seven days, in a few lines.
    icon: git-branch
    prompt: Tell me what changed in this project over the last seven days, in a few lines.
`
