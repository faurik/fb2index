fb2index [![License](http://img.shields.io/:license-gpl3-blue.svg)](http://www.gnu.org/licenses/gpl-3.0.html) [![Pipeline status](https://gitlab.com/opennota/fb2index/badges/master/pipeline.svg)](https://gitlab.com/opennota/fb2index/commits/master)
========

[На русском](README.ru.md).

## Databases

By default fb2index keeps its metadata database in memory (SQLite). Pass
`-db ПУТЬ` to store it in a SQLite file, or `-db mysql` / `-db postgres` to use
an external MySQL or PostgreSQL server. See [README.ru.md](README.ru.md)
(the Russian documentation is the most complete) for configuration files,
server setup, and schema loading instructions.

Incremental re-indexing works only with a persistent database: fb2index
remembers the size and modification time of every indexed file (table
`indexed_files`) and re-indexes only new or changed files on the next run,
cleaning up rows of files that disappeared. The default in-memory database
is lost on every run, so all files are re-parsed each time. To force a full
re-index against a persistent database, pass `-reindex`: existing rows are
deleted first, then every file is indexed from scratch.

## Docker

A multi-stage `Dockerfile` is included; build and run it like this:

    docker build -t fb2index .
    docker run --rm -p 8080:8080 -v ./books:/data fb2index -r /data

The default in-memory database works anywhere but is lost when the container
exits; pass `-db /data/index.db` (with a volume on `/data`) to persist a
SQLite file. For an external MySQL/PostgreSQL server, mount the ini file
into the working directory, e.g. `-v ./postgres/postgres.ini:/data/postgres.ini`,
and pass `-db postgres`.

# Donate

**Bitcoin (BTC):** `1PEaahXKwJvNJGJa2PXtPFLNYYigmdLXct`

**Ethereum (ETH):** `0x83e9607E693467Cb344244Df10f66c036eC3Dc53`

![Screencast](/screencast.gif)

