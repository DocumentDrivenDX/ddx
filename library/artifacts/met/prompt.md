# Write a metric document

Copy `template.md` to the project’s metrics directory. Choose an unused
`MET-NNN` ID and list the documents the metric serves under `ddx.depends_on`.

Name the observation, its unit, and how a reader can reproduce it. Record the
source, sampling conditions, and any target or limit that guides a decision.
Use `ddx doc validate` to check the document links.
