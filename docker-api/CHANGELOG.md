# Changelog
All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
this project does NOT adhere to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## 2.24.0
### Added
- `StopDockerImageBuild` (unary call, request `buildId`): stops a build container on request. The swarm service of every build now carries the label `mydocker.build.id`, and the call removes the services that carry exactly the requested id, so it never touches another build or a student environment. The outcome is in the response (`stopped`, `error`), never a gRPC error: a build with no service, or whose service vanished meanwhile, is not an error, an empty id and a failed list or removal are. The worker of the stopped build ends as a failed build ("build stopped") and removes the build volume, retrying within the cleanup budget as the container may still hold it for a moment. A build started by an earlier Go API has no label, so a stop finds nothing to remove. Needs back 2.39.0, which sends the call
- Autoscaling stops creating VMs for a type after 3 consecutive failed Swarm joins (fixed threshold, counted in memory). A VM of a type in the list that is still absent from Swarm after the scale-down grace period counts once as a failed join, and is destroyed as before; the first time a VM of the type is seen in Swarm, the count of that type goes back to zero. At the third failure the Go API logs an error and sends the infra mail alert `[Autoscaling stopped] type <type>`, which lists the VMs that never joined; a failed mail is only logged. While a type is stopped, scale-up creates no VM for it and logs a warning at each pass, and the other types are not affected. Types no longer in the list (deleted, or max 0) raise nothing. Creation resumes after a restart of the Go API, or when a push of the back names the type in `InitAutoscalingRequest.changedOwner` (field 2), as the back does when an administrator creates or saves it; a push naming no type resumes nothing. Needs back 2.39.0 for the field
### Fixed
- A deploy container is stopped when it runs past the new config key `DeployTimeout` (a Go duration, `60m` when absent; the Ansible collection does not set it, so platforms get `60m`). Before, the wait for it had no limit, so a deployment that never ended was waited on for ever. At the limit the Go API stops the container and reports ERROR to the back with the message "Deployment stopped after reaching the time limit of <limit>: check the cluster VMs against the Terraform state, a stop during terraform apply can leave VMs outside of it". An empty, invalid, zero or negative value falls back to 60m (an invalid one is logged as a warning), and the value is read at each deployment. A deploy container found older than the limit before a new launch is stopped so that the new deployment replaces it. Progress sends run off the wait loop, so a back that stops reading the stream cannot keep the limit from stopping the container, and each Docker call made after the limit has its own time bound, so a daemon that stops answering cannot hold the deployment lock for ever

## 2.23.0
### Added
- `ContainerRequestOptions.noInternet` (field 19): the student service joins only the overlay named by the new config key `CaddyInternalNetwork` (created with `--internal`, Caddy attached to it) and publishes no port, so the lab has no route out while its HTTP ports stay reachable through Caddy by hostname. The lab is refused when the key is empty or the network is not internal. No port is taken from the pool; a returning student gets the HTTP hostname back from the service labels. Deploy this version before a back that sends the field: an older Go API ignores it and starts a lab with internet
- While `CaddyInternalNetwork` is set, every lab's Caddy site, with or without internet, answers 403 to a request coming from the subnets of that network. Code in a no-internet lab could otherwise ask Caddy, which sits on the same network, for any lab's hostname, including a lab with internet. A browser never comes from that network. The subnets are read from the network at each start, falling back to the last subnets read, then to those on running labs' refusal labels (they survive a Go API restart); with none known, the lab starts without the refusal and the Go API logs an error. At start and then every minute, a pass adds the refusal to every lab site that lacks it, such as labs running before the upgrade, by a label-only service update that does not restart the lab. A no-internet lab starts only once a pass found every lab site refused and had nothing to add (a pass that added labels waits for Caddy to reload them, so the gate opens at the next pass); a lab removed during the pass does not count: just after the Go API starts, after a failed pass, or while a lab without the refusal is being created and until a pass that began after its creation, it is refused, normally for at most a minute. A TTL extension (`DelayDeletion`) that meets such a label update retries once with a fresh read. A no-internet lab whose command holds a port variable is refused, as the back already does. Known limits: if the Caddy controller takes more than a minute to apply labels, or the Go API restarts right after a pass added them, the gate can open before Caddy refuses on those labs; if Docker can neither inspect the network nor list services but still creates them, an ordinary lab can start without the refusal until the next complete pass. Labs on the internal network can still reach each other directly: the lab's own password (Jupyter token) is the only barrier there
### Fixed
- A running lab whose Swarm service still lists failed tasks from an earlier crash or a worker reboot is reported running again, instead of failed with "service has N failed tasks and is unstable". Failed tasks now count only while no task of the service runs

## 2.22.0
### Added
- At startup the Go API pulls the complete list of autoscaled types of its cluster from the back (`GET <BackUrl>/internal/autoscaling/<BackClusterName>/compute-types`, token sent in `X-Autoscaling-Token`), in the background so the gRPC server serves meanwhile, retrying from 5 s up to every 5 min until a list is loaded. A push of the back loads it too and ends the retries. New config keys `BackUrl`, `BackClusterName` and `BackToken`; without `BackUrl` nothing is pulled
- Config key `StudentVolumeSeed` (default `true`) turns the seed off
### Changed
- Scale-down destroys nothing until a complete list of types is loaded, by the pull or by a push of the back: without one every VM looks orphaned. A push of the back now replaces the whole list of owners at once
### Fixed
- A course with a forced run uid and saved student work now starts. Its work volume (`{userId}-{courseId}`) stayed owned by root, so the image's start script failed on its first write and the task restarted until Swarm marked the service unstable. Before the lab starts, a volume-init one-shot (`volume-init-<name>-work`) now gives the work volume to the run uid with the ownership steps the student volume gets (root and direct entries, then the capped walk), the same refusal markers and the same log line, whether or not the student volume is on. It also re-owns, within the walk cap, a work volume left by a session under another uid. A refused step is reported as on the student volume and does not stop the start, so a work volume whose `chown` is refused can still be unwritable. The work volume is never seeded and nothing is written into it. A course without a run uid gets no work-volume step, and the student volume's one-shot keeps its command and spec
- A volume-init one-shot whose task fails or is rejected is now removed before the start fails. Before, it stayed registered under its fixed name and Swarm refused the next start of the same lab. When that removal is refused too, the one-shot stays, and the next start of the lab clears it before creating its own, unless its task still runs. That check is best effort and bounded to 10 s: when the Docker API does not answer it, the creation is still attempted, and fails on the name conflict if a leftover holds the name
- A course command word that is one whole single-quoted string, such as the script of `sh -c '...'`, now reaches the lab without its quotes and with its content as written. Before, `sh` received the quotes and the task exited 127 on every restart. Other words are split as before: a word mixing quoted and unquoted parts keeps its quotes, and nothing is expanded. A `""` in a command no longer makes the Go API panic: a whole `""` word gives an empty argument
- A new student's first start on a course with a forced run uid no longer gets a student volume owned by the image's user. Docker copies the image's content at the mount point into an empty volume with the image's owner and mode, after the volume-init has run on it. The volume-init now first writes a `.profile` and a `.bashrc` into an empty volume and gives them and the volume root to the run uid, so Docker skips the copy. The `.profile` is the stock Debian/Ubuntu skeleton; the `.bashrc` is the skeleton as the Jupyter stack images ship it (colour prompt and `ls` aliases on), and it enters the course environment (micromamba activation script if present, else the conda hook if `conda` is on the `PATH`). A volume that holds anything is left alone, and a file already in place is never overwritten. A volume that holds another start's unfinished seed (its temporary files `.mydocker-seed.XXXXXX`, with at most `.profile` and `.bashrc`) is waited on for up to 60 s; temporary files still there after that are removed as abandoned and the volume is judged again. No other file is ever removed. Image content at the mount point no longer reaches a new student's volume. When a write fails the step removes what it wrote, so the next start retries; any failure prints `volume-init refused: seed exit <code>: <first error line>`, and the start goes on as before

## 2.21.1
### Fixed
- A volume-init step that fails, such as a chown or chmod the volume refuses or a directory find cannot read, no longer fails the lab start: the step prints `volume-init refused: <step> exit <code>: <first error line>` and the next steps still run. Steps are named by position (`root chown`, `chmod row N`, `change_owner row N`)
- The volume-init log line now lists the refused steps, and is logged at error level when the task failed, a step was refused, or the ownership walk did not finish clean (cap hit, chown refused deeper in the tree, directory find could not read), so it shows on a Go API running at `LogLevel: error`. The walk line now carries the first error find printed
### Changed
- The `paths` chmod and the `change_owner` chown of the volume-init run one process per batch of files (`-exec {} +`) instead of one per file

## 2.21.0
### Added
- `ContainerRequestOptions.slurmApiContainerParams` (field 17): when the back sends both a Slurm key and endpoint, the student container gets them as `SLURM_API_KEY` and `SLURM_API_ENDPOINT`. Without them the container environment is unchanged
- `ContainerRequestOptions.runUid` (field 18, `uid` or `uid:gid`): when set, the student container runs as that user, and the volume-init job gives the student volume to it at every start, the root and its direct entries always, and the rest of the tree through a stat-only walk capped by the config key `VolumeInitWalkSeconds` (default 120 s) that chowns mismatched entries in small batches as it finds them, so a walk cut by the cap keeps what it fixed. `change_owner` paths keep their chmod but skip their chown for such a course. Volume-init now also runs for a course with no paths when `runUid` is set. Empty keeps today's behaviour. A value other than positive integers fails the start
### Fixed
- The debug log of a service creation masks `MYDOCKER_PASSWORD` and `SLURM_API_KEY`; the container password used to be logged in clear

## 2.20.4
### Fixed
- A container that fails to start, including a failed service lookup before its creation, is reported with the generic error key `container.start-failed` and the technical reason, instead of leaving the start pending

## 2.20.3
### Added
- TLS authentication and an Rclone configuration to download the inventory in the deployment image
### Fixed
- A Terraform node that never joined the Swarm is destroyed after a 15-minute grace period, even when the minimum idle count would keep it. It used to stay up and billed indefinitely

## 2.20.2
### Fixed
- New container credentials get a 16-character password instead of 10, since recent filebrowser images refuse passwords under 12 characters. Stored credentials supplied by the back end are preserved whatever their length, since the course image may have persisted the old password

## 2.20.1
### Fixed
- The cleaning cron removed any swarm service whose task exited 0, including services this API never created. On a reboot it deleted caddy, postgres and the frontend 22 seconds after boot, leaving the platform down; the service object is gone in that case, so no restart policy or replica count recovers it. Completed tasks are now reaped only for services labelled `mydocker.oneshot`, which the three one-shot jobs set on the services they create: the image build, the data save and the student-volume init. Each already removed its own service on its happy path, so the reaper is the fallback for a job this process stopped following. Student labs are unaffected: they carry `deleteAfter`/`deletionTime` and belong to the other sweep
- A lab whose `deletionTime` label was missing or unparseable was deleted on the next tick instead of kept: the sweep logged the parse failure and carried on with a deletion date of zero, which is always in the past. Those labels arrive from the back end with the create request, so a caller that omitted or mangled the field lost the environment within five minutes. Such a service is now left alone, and a failure to list services stops that sweep rather than falling through it


## 2.20.0
### Changed
- The autoscaler draws an instance type at random among those configured for the owner, then a region at random within that instance type. `OwnerAutoscalingConfig` carries `instancesRegions` in place of a single `instanceType` and a shared region list, which is not wire compatible with earlier back end releases

## 2.19.0
### Changed
- Return logs by node, and add the image and environment name to the logs response
- Return environment logs per task instead of per node, ordered by slot then creation time, so a restart reads as its own entry; `LogResponse.logs` is now a repeated message and field 1 is reserved
- Read log streams with the Docker stream decoder on the environment and deploy paths, which keeps lines of eight bytes or fewer, stops truncating output at a read gap, and no longer leaks a goroutine per read

### Added
- `LogsTailLines`, default 2000, caps the lines kept per task and flags a truncated entry, and a single line is capped at 64 KiB so output with no newline cannot grow without bound
- `LogsMaxTasks`, default 20, caps how many task log streams one request reads; older attempts are counted in `omittedTasks` rather than dropped silently
- A task whose output cannot be read is returned with `readError` set instead of being skipped, so an unreadable attempt is distinguishable from one that printed nothing
- `make proto` regenerates the Go binding with the pinned toolchain, protoc 26.1, protoc-gen-go v1.33.0, protoc-gen-go-grpc v1.3.0

## 2.18.18
### Added
- Substitute `{{PORT['<port>']}}` placeholders in a course command with the host port mapped to that container port, leaving anything malformed or out of range as literal text

## 2.18.17
### Fixed
- Roll back the build volume and copy container when preparing a build fails, instead of leaking a 5 GB image
- Log a failed removal of the volume init service instead of discarding the error

## 2.18.16
### Added
- Mount a list of volumes in readonly mode to all containers

## 2.18.15
### Added
- Request datetime for named workers

## 2.18.14
### Added
- Active courses by user

## 2.18.13
### Added
- Number of users that have an environment running by course

## 2.18.12
### Fixed
- Bug in handling containers with failed tasks

## 2.18.11
### Changed
- Make the mount path of the student volume into the container that fixes permissions a fixed path instead of student volume path

## 2.18.10
### Fixed
- Filter nodes that are down when checking if a node with course-id label exists

## 2.18.9
### Fixed
- Get Node IP

## 2.18.8
### Added
- Monolithic variable to determine whether to add node==worker constraint + determine which node ip to return

## 2.18.7
### Fixed
- Container status cronjob

## 2.18.6
### Added
- Check if a node with a courseId label exists
- Change permissions of passed paths before starting the container

### Fixed
- Add shared-pool label if a worker has no course ids

## 2.18.5
### Fixed
- Fix concurrent map access with mutex protection in containerStatusService


## 2.18.4
### Added
- Add labels to resources that have been reserved by course sessions

## 2.18.3
### Added
- Improve CPU usage due to portsWorker function infinit loop & mutex

## 2.18.2
### Fixed
- Container name parser for test container

## 2.18.1
### Fixed
- Fix build docker image with kaniko

## 2.18.0
### Added
- Send container swarm state
- Add timestamp to container logs
- Add docker environment to deploy / dev the application
- Add Docker Host configuration

## 2.17.7
### Added
- SYS_PTRACE capability to created containers
- Disabled healthcheck for all created containers

## 2.17.6
### Changed
- Caddy in ditributed mode (controller + server)

## 2.17.5
### Fixed
- Websocket connection interruption when a container is added to the swarm adn Caddy reloads configuration

## 2.17.4
### Fixed
- Workaround for replicated jobs not being stopped upon completion
## 2.17.3
### Fixed
- List tasks instead of services for completed services deletion

## 2.17.2
### Fixed
- Delete services when exit is successful (before recreation and periodically)

## 2.17.1
### Fixed
- Stop services when exit is successful

## 2.17.0
### Added
- Reverse proxy to containers
- Parse and pass a command to service arguments
- Add Student Volume on container creation
- Return creation error message

## 2.16.2
### Added
- Manually stop autoscaling by creating a file

## 2.16.1
### Added
- Pass registry credentials to build image

### Fixed
- Build image on node with same volume_backend swarm label

## 2.16.0
### Changed
- Optional disabling of the volume precreation (used only for RBD)
- Put AdminImage in config and rename module

## 2.15.0
### Added
- Add GetNodeIP gRPC Request/Response

## 2.14.2
### Fixed
- Use follow in logs retrieval for build

## 2.14.1
### Fixed
- Use string array for env vars to avoid key lowercase in unmarhsalling

## 2.14.0
### Changed
- Use env vars from config for auth in deploy containers

## 2.13.3
### Added
- More logs

## 2.13.2
### Fixed
- Provision in scale up only if there are missing gpus or previous job has failed
- Fix infinite loop in scaledown if a manual node is idle

## 2.13.1
### Added
- Tests in CI
- Refacto to inject interface of Docker client in scaledown service and scale down taking into account manual idle nodes

## 2.12.1
### Fixed
- Fix logs reading using follow option
- Add "skipped" deployment status

## 2.12.0
### Added
- Support autoscaling across regions
- Send email if autoscaling fails with container logs

## 2.11.1
### Added
- Configure manually added nodes for autoscaling and run autoscaling for idle nodes even if no pending services

## 2.11.0
### Added
- Specify owner for infra scheduled deployment

### Changed
- Do not fail scale down if a swarm node is unreachable

## 2.10.1
### Fixed
- Catch nil pointer for services with no resources

## 2.10.0
### Added
- Add autoscale up and autoscale down using a dedicated terraform state and config received from the Back microservice
- Build images only on Swarm workers with label `volume_backend` equal to `rbd`

## 2.9.0
### Added
- Handle deletion for environments scheduled to be deleted

### 2.8.0
- Use new volume driver centralesupelec/mydockervolume
- Change config.yml format to handle multiple registries credentials and optional authentication

## 2.7.1
### Changed
- Remove only services for sessions of cleaned courses

## 2.7.0
### Added
- Add service to shutdown container

## 2.6.0
### Added
- Add labels constraint and gpu resource handling
 
## 2.5.1
### Added
- Fix volume creation

## 2.5.0
### Added
- Add route to get logs

## 2.4.3
### Fixed
- Fix deploy environment

## 2.4.2
### Fixed
- Merge count if multiple worker have the same region and same flavor

## 2.4.1
### Fixed
- Do not override infra deployment status at the end

## 2.4.0
### Added
- Try to delete service with label `deleteAfter` every 5 minutes if `deletionTime` is passed

## 2.3.1
### Fix
- Activate Kaniko cache

## 2.3.0
### Added
- Can use pregenerate login (used to keep user and password for the same course)

## 2.2.0
### Added
- Auto scale up infra

## 2.1.0
### Added
- Pre create CEPH volumes

## 2.0.1
### Added
- Change random password available runes

## 2.0.0
### Breaking changes
- Update `.proto` schema

## 1.10.0
### Added
- Push build image to different registry specify by `BuildImageRepository` in config
- Save user submission in Ceph FS directory with the name of the student

## 1.9.1
### Fixed
- Pull BuildImage from Harbor registry

## 1.9.0
### Added
- Send build log to back

### Changed
- Handle multiple ports for container creation

## 1.8.3
### Fixed
- Pull SAVE_IMAGE before copying context

## 1.8.2
### Changed
- Use map to associate user_id to email

## 1.8.1
### Changed
- Allow handling subfolder in context archive

## 1.8.0
### Changed
- Allow to configure ressource limit by course

## 1.7.3
### Fixes
- Allow setting incoming message size (default size to 5Go)

## 1.7.2
### Changed
- Authenticate to MyDocker registry to fetch admin image

## 1.7.1
### Fix
- Create submission volume at the correct size

## 1.7.0
### Added
- Add possibility for admin users of building and testing docker image

### Fixes
- Fix save student workdir can throw index out of range error

## 1.6.6
### Fixed
- Set manually the options for submission volume

## 1.6.5
### Fixed
- Find submission volumes only by names because labels do not appear on volume list on Swarm manager 

## 1.6.4
### Fixed
- Disable multi mount protection to allow mounting by save container

## 1.6.3
### Fixed
- Fix data saving by using a service instead of a container

## 1.6.2
### Fixed
- Pull rsync image before creating the container

## 1.6.1
### Fixed
- Fix port retrieval for existing containers

## 1.6.0
### Changed
- Volumes mount on admin containers are now read-only

## 1.5.0
### Added
- Add new GRPC `saveData` method to snapshot an existing volume `{userId}-{courseId}` in an upserted `{userId}-{courseId}-submission` volume
- Add new GRPC `getAdminContainer` method to expose all `{userId}-{courseId}-submission` volumes in a new service with web file browser

## 1.4.0
### Added
- Save student workdir

## 1.3.2
### Fixes
- Return IPs of an available worker

## 1.3.1
### Fixes
- Read config before parsing it

## 1.3.0
### Added
- Support external `config.yml`

## 1.2.0
### Added
- Support HTTP connexion type
- Allow to configure expose port via the protobuf request
