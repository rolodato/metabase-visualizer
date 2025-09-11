# Metabase Visualizer

This tools helps you visualize historical data from any Metabase instance.

You can see background tasks such as subscriptions in a timeline, with details on the related resources such as questions, dashboards, and notification destinations.

## How it works

```
$ metabase-visualizer my-instance.db
Created new database at /Users/rolodato/my-instance.db
Opening the web UI at <http://localhost:3333>...
```

`metabase-visualizer` reads or creates the DuckDB database at the file `./my-database.db`.

When you load an empty database, at a minimum you'll need to provide:

* URL for the Metabase instance
* An admin API key for this instance

The API key will *not* be stored in the visualizer database. It is kept in memory by the backend and only used to ingest data from the Metabase API. It is not needed to visualize already-ingested data.

## Why not Usage Analytics?

Usage Analytics is not available for Starter customers or Open Source users.

Metabase does not have a timeline visualization customizable enough to show this data in a useful way.

Tools like this can be used as a sandbox to validate different approaches that could make it into the product someday, while still being useful for older Metabase versions.

## Why not access the application database directly?

Can't be done for Cloud customers without a very good reason.

This is often impossible for self-hosted customers as well.

## Why not parse logs?

There are benefits to parsing logs, such as not requiring customers to install/use additional tools. There are also some downsides:

* Log formats are unpredictable and can be modified or processed externally by customers
* Keeping a large volume of logs for a long time requires additional infrastructure, which is not necessarily required to run Metabase
* Logs are typically not backed up, and are ephemeral unlike the application database
* The content of logs can change subtly between Metabase versions. Adapting to API breaking changes is usually easier than handling logs from multiple versions
* Unlike logs, the Metabase API is guaranteed to exist for all customers, deployment types, configurations and versions

## Why does this require a backend? Can't it run entirely from a browser?

In theory, yes, because DuckDB supports WASM. I decided against this to not spend as many [innovation tokens](https://boringtechnology.club/#17) on an unverified concept.

The backend is written in Node.js in case it ever makes sense to run this in a browser in the future, while hoping that performance is not an issue for the volume/complexity of data that we're handling.

## Why does this need a database? Can't we load and filter all the data on the browser?

The volume of data we're expecting to analyze with this tool is probably manageable by most browsers, but we don't have much room to grow.

Having a database makes it possible to ingest data from a Metabase instance once and share it with others as a convenient single file.

## Similar tools

### https://github.com/paoliniluis/metatask-timeline-viewer

Takes a log file as input instead of tasks from the API. It does not ingest related resources such as subscriptions or database connections.

The benefit of only using log files is that they're immediately accessible to customers, without needing to access any tools. It might not work across Metabase versions or setups with custom logging.

Obtaining log files for a long enough period of time can be a challenge. The `/task` API returns all tasks from the beginning of time, before they're pruned by the `task-history/cleanup-task-history!` task once per day (hardcoded to keep up to 100.000 tasks).