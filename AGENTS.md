# Repository Guidelines

RouteGUI is at the initial setup stage. The checkout has no application source, tests, assets, or build configuration. Use the guidance below when introducing the first implementation.

## Project Structure

Choose a layout that fits the implementation language and its build tools. Document the entry point, test locations, and any runtime assets in the README when those files are added. Create directories as they acquire content so the documented layout matches the checkout.

## Local Development

Build, run, and test commands are still undefined. When adding the first runnable component, document its prerequisites and the exact commands to install dependencies and start it from the repository root. Verify the instructions from a clean checkout and describe what a successful launch looks like.

## Coding Style and Tests

Follow the chosen language’s standard indentation and naming conventions. If introducing a formatter or linter, check in its configuration and document the command contributors can run locally.

Add tests alongside the behavior they verify, using the test runner’s discovery conventions. For a bug fix, name the regression test after the observable behavior and verify that it fails before the fix and passes afterward.

## Commits and Pull Requests

There is no available Git history to establish a commit convention. Use short, imperative subjects that describe the change, such as `Document local setup`. In a pull request, explain the change and how you verified it. Link a related issue when available and include a screenshot when a change affects the interface.
