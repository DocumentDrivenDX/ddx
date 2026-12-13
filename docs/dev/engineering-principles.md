# DDx Engineering Principles

## Keep documents with the project

Use Markdown and stable document IDs. Declare upstream relationships with
`depends_on` so readers can follow them in the browser and validate them
from the command line.

## Make review state visible

Show which documents need review and make their history available through
Git. Let readers inspect the actual change and record a review after reading it.

## Preserve user files

Keep writes scoped to the requested project or install folders. Back up files
before changing them. Use Git to review and commit edits.

## Share resources as plain files

Use packages for reusable prompts, personas, and templates. Keep project
bindings in settings so people can see which persona serves each role.

## Keep the browser local

The document browser reads the checkout and listens on the local machine.
Its derived index can be rebuilt from the project files.
