# Jobs

A job runs a container until it ends: a copy of a database every night, a report on Mondays, a file to convert. It starts when you ask or at set times, and you see how each run went.

A program that should never stop, such as a site, is a [container](containers.md). For something you run only once, there is [`capibox run`](containers.md#run-something-once).

## Copy a database every night

This file copies the database `blog-db`, made in [Containers](containers.md#a-site-and-its-database), at 3:00 every day. The copies go to a volume, a folder that stays when the job ends, and are deleted after 14 days:

```yaml
# copy.yaml
kind: volume
name: blog-copies
sizeMb: 5120
---
kind: job
name: blog-copy
image: mariadb:11
schedule: "0 3 * * *"
command:
  - sh
  - -c
  - |
    set -e
    mariadb-dump -h blog-db -u app blog_db > /copies/blog-$(date +%F).sql
    find /copies -name '*.sql' -mtime +14 -delete
    ls -l /copies
env:
  MYSQL_PWD: {secret: blog-db, key: password}
volumes: [blog-copies:/copies]
retries: 2
timeoutSec: 1800
```

Do not wait for the night to try it:

```bash
capibox apply -f copy.yaml
capibox job run blog-copy
capibox job logs blog-copy -f
```

The last command shows what the run writes until it ends, which here is the list of copies. In the panel, open **Jobs** and choose **New job**.

### Bring a copy to your computer, or put one back

```bash
capibox volume file list blog-copies
capibox volume cp blog-copies:blog-2026-12-28.sql .
capibox run mariadb:11 -i --env MYSQL_PWD=secret:blog-db/password -- mariadb -h blog-db -u app blog_db < blog-2026-12-28.sql
```

The first lists the copies, the second brings one to your computer, and the third puts it back. The third replaces what is in the database with what was in the copy.

These copies are on the same server as the database. Take them elsewhere from time to time, or keep the [backups](backups.md) of the server on another machine: they include the files of volumes.

## When it runs

`schedule` has five parts: minute, hour, day of the month, month and day of the week. `*` means every one.

| `schedule` | When |
|---|---|
| `0 3 * * *` | Every day at 3:00 |
| `*/15 * * * *` | Every 15 minutes |
| `0 8 * * 1-5` | Monday to Friday at 8:00 |
| `0 6 1 * *` | The first day of each month at 6:00 |
| `0 18 L * *` | The last day of each month at 18:00 |
| `0 18 LW * *` | The last weekday of each month, Monday to Friday, at 18:00 |
| `CRON_TZ=America/Sao_Paulo 0 3 * * *` | Every day at 3:00 in São Paulo |

Without `CRON_TZ`, the hour is the one of the server's clock. `capibox job show blog-copy` says when the next run is. A run whose time comes while capibox restarts starts when it is back. When the server was off for more than an hour, that run is skipped.

Without `schedule`, a job runs only when somebody starts it.

## The fields of a job

| Field | What it says | When left out |
|---|---|---|
| `timeoutSec` | How many seconds a run may take, up to 7 days | One hour |
| `retries` | How many more times a failed run is tried, up to 20 | None |
| `concurrency` | What to do when it is time and a run is still going | `skip` |
| `historyLimit` | How many runs are kept | 50 |
| `paused` | `true` holds the schedule | `false` |

Between tries it waits 10 seconds, then 20, then 40, up to 5 minutes. With `concurrency`, `skip` lets that time pass, `queue` starts when the other run ends, and `replace` stops the other run. A run started by hand does not wait.

`image`, `command`, `env`, `volumes`, `files`, `memoryMb`, `cpus` and `helpers` are the same as in a [container](containers.md#the-fields-you-use-most). A volume has to exist before the job uses it, or be in the same file.

## Everyday tasks

| I want to | Command | In the panel |
|---|---|---|
| Run it now | `capibox job run blog-copy` | **Actions**, **Run now** |
| Run it now with another variable, this time only | `capibox job run blog-copy --env REGION=north` | |
| Wait for the end of the run, in a script | `capibox job wait blog-copy` | |
| Read what the last run wrote | `capibox job logs blog-copy` | **Logs** |
| List its runs | `capibox job runs blog-copy` | **Actions**, **Runs** |
| Read an older run | `capibox job logs blog-copy --run 01a2bc64` | **Logs**, and choose the run |
| Stop what is running | `capibox job stop blog-copy` | **Actions**, **Stop the run** |
| Hold the schedule | `capibox job edit blog-copy --paused` | **Edit**, **Paused** |
| Delete it, with its history | `capibox job delete blog-copy` | **Actions**, **Delete** |

`--run` takes the start of the id that `capibox job runs` shows. `capibox job wait` ends with an error, and says why, when the run fails. Of what a run writes, the last 2,000 lines are kept, up to 64 KB.

## When a run fails

`capibox status` names the job, and `capibox job runs` gives the reason:

| The reason | What to do |
|---|---|
| `exited with code 1`, or another number | The program itself failed. Read the last lines it wrote, with `capibox job logs` |
| `stopped after the 30m0s time limit` | Raise `timeoutSec`, or find out why it takes so long |
| `stopped: the volume is full` | Give the volume more room: `capibox volume edit blog-copies --size-mb 10240` |

When a run did not start at its time, see whether the job is paused, whether the run before was still going, and which clock the server uses. A run that the server cut by restarting counts as failed.
