# Health and Updates

## Is DDx working here?

```bash
ddx doctor             # binary, git, config, library, project structure
ddx doctor --plugins   # plugin manifests and skills
ddx config --validate  # configuration file
ddx verify             # files of installed packages
ddx version
```

## Are the documents current?

```bash
ddx doc stale          # artifacts whose upstream changed
ddx doc validate       # graph integrity
```

See `reference/documents.md`.

## Is anything out of date?

```bash
ddx outdated           # installed packages with newer versions
ddx update --check     # updates and the files they would change
ddx update             # apply; DDx does not commit
ddx upgrade --check    # newer DDx binary
ddx upgrade            # replace the binary
```

Ask before running `ddx update` or `ddx upgrade`; both change files.
