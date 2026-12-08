# Changelog
All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](http://keepachangelog.com/en/1.0.0/)
and this project adheres to [Semantic Versioning](http://semver.org/spec/v2.0.0.html).

## 2.39.0
### Added
- An image build in progress can be stopped by anyone who can edit the image: `POST /images/{id}/build/{buildId}/stop` kills the build container through the Go API of the build's cluster (new unary call `stopDockerImageBuild`, with `StopDockerImageBuildRequest` and `StopDockerImageBuildResponse`) and marks the build failed with the message "Build stopped by a user.". It answers 404 when the build does not belong to the image and 409 when the build is not in progress. A kill that fails (no channel to the cluster, an error of the Go API, no answer within 10 seconds) is logged and the build is marked failed anyway. A build that is no longer in progress is final: a late answer of the Go API for it is ignored. Needs Go API 2.24.0 to kill the container, and front 2.33.0 for the Stop button
- A build in progress for more than 3 hours is stopped and marked failed with the message "Build stopped: in progress for too long.". The limit is `docker_image_build_timeout_in_milliseconds` (default 10800000) and the check runs every `docker_image_build_timeout_check_in_milliseconds` (default 60000). A build is dated from its new column `docker_image_build.created_on` (changeset 56), filled for existing rows with their `updated_on`, or the time of the upgrade when it is missing: a build already in progress whose last update is more than 3 hours old is stopped at the first check after the upgrade
- `POST /auth/logout` ends the session on the server: it records the instant in the new nullable column `users.tokens_valid_after` (changeset 57), and every token of that account issued at or before it is refused with a 401, in every tab and on every device. It answers 204, and writes nothing when the call carries no valid token. Needs front 2.33.0, which calls it at sign-out
- The script `scripts/sql/dedupe-activity-log-records.sql` deletes the rows of `activity_log_records` that repeat within one clock hour. Rows are identical when `user_id`, `user_email`, `model_name`, `model_id` and `action` are equal (a null equals a null, not an empty string); when a group of identical rows in the same hour has more than two, only its lowest id is kept. Rows with no `created_on`, and rows another table references through a foreign key, are never deleted. It is run by hand with `psql` 13 or later, not inside `--single-transaction`: `psql -X -v ON_ERROR_STOP=1 [-v batch_size=N] [-v apply=1] -f scripts/sql/dedupe-activity-log-records.sql`. Without `apply=1` it deletes nothing and prints `rows_to_delete=<n>`; with it, it deletes in transactions of at most `batch_size` rows (default 10000), each committed before the next, and prints `deleted=<n>`. It does not run `VACUUM`: freeing the disk space is a separate step
- Creating or saving an autoscaled compute type names it in the push of the cluster's list to the Go API, in the new `InitAutoscalingRequest.changedOwner` (field 2), so that a Go API that stopped creating VMs for that type starts again. The push after a deletion or a deployment names no type and resumes nothing. Needs Go API 2.24.0: an older Go API ignores the field
### Changed
- The session token's default lifetime is 1 hour instead of 24 (`app.jwtExpirationInMs`, default now 3600000; `LtiJwtService` reads the same property). A platform that sets the property keeps its own value: set it to 3600000 to get the 1-hour session. Every authenticated call answers with a fresh token in the `X-Refreshed-Token` response header (exposed to other origins), valid for a full lifetime from that call and carrying the same subject, email, origin and course: a page that keeps calling the back keeps its session, and an idle one ends after one lifetime. A token whose origin is missing or unrecognised is not renewed. Needs front 2.33.0, which keeps the fresh token
- A magic-link session now names the course it was opened for (claim `courseUuid`), and every call re-checks that the course is still open to external access, with the condition the sign-in applies: a deleted course, external access turned off or an expired external access date closes it. A closed, unknown or malformed course makes the token refused with a 401, so the guest asks for a new link. Upgrade note: a magic-link token issued by 2.38.0 has no `courseUuid` claim and is refused by this version, so every user signed in through a magic link is signed out at the upgrade and has to open their link again. Sessions opened through CAS, OIDC or LTI never consult a course and are not affected
- `GET /admin/deployment` answers a page instead of the whole list: `page` and `size` select it (25 per page by default), newest first, and each item keeps its `type`. Before, it answered every deployment in one array. Needs front 2.33.0
### Fixed
- A failed autoscaling init for a cluster is logged with the cluster name and the real error. Before, the log call itself failed with "Format specifier '%s'", which turned a deployment reported DONE by the Go API into ERROR (with the deployment error mail) and replaced the Go API's error text of a failed one
- Saving a compute type that would be a second one without an identifier (empty technical name) in its cluster answers 400 before anything is saved; before, the row was stored and the page showed an error. The rule is now "at most one per cluster" (types without a cluster count as one group), checked on create and update. Deleting the compute type without an identifier is allowed and answers 200; before, it answered 400 although the row was deleted. Create, update and delete run in a transaction
- A call made to every cluster (connected users per course for the admin course list, active courses per user) gives each cluster a deadline, `go.app.fanout-deadline` (default 5s; a duration such as `1500ms`, a bare number is milliseconds; below 1 ms the back refuses to start), and skips a cluster that fails, does not answer in time, or has no current channel (created, edited or deleted since startup), with a warning that names it. Clusters are asked one after the other, so each unreachable cluster adds up to one deadline. Before, a cluster whose port drops packets held the admin course list for the whole TCP connect timeout
- The final status of a lab start (OK or KO) is kept until the student's page reads it. Before, a status tick of the Go API that arrived before the watch was switched off consumed the record, and the page then waited for ever on an empty answer. A new start now discards a final status nobody read, so it is not answered with the result of the previous start; a pending or checking record is kept
- The admin course list counts a course's users from its enrolments at each request. Before, it showed the stored counter `courses.number_of_users`, which only went up when a user was added to a course and never came down, so it drifted from the real count. The column is no longer shown or incremented. The list can still be sorted by that number
- `GET /docker/{courseId}/save-state` answers `savedAt: null` for a course whose work was never saved. Before, the call failed with a null pointer error until the first save

## 2.38.0
### Added
- A course can cut its labs' internet access (exams) through `noInternet`, stored in the new column `courses.no_internet` (not null, default false, changeset 54) and sent to the Go API as `ContainerRequestOptions.noInternet` (field 19). A null value on update keeps the stored one, so a front that does not send the field cannot turn internet back on. Saving such a course answers 400 when it has no HTTP port, requires a port that is not HTTP, or uses a port variable in its command. When a lab of such a course comes back with a published port (an older Go API), the back records a failed start without address, port or credentials and shuts the lab down. Needs the Go API with field 19 deployed first: an older Go API ignores the field
- The content block `login-announcement` is readable without being logged in: `GET /content/login-announcement` answers 200 with the block when it is enabled and 404 when it is disabled or absent, with or without a token. Every other slug, `welcome` included, still needs a logged-in user. Changeset 55 seeds the block disabled, with an instruction text for administrators, unless a block with that slug already exists: such a block (created by an administrator under the title "Login announcement") is kept as it is, and becomes public if it is enabled, so check it before upgrading. Administrators enable it and write its text (a holiday closure notice, for example) from the content admin page. Shown by a front with the login-page banner

## 2.37.0
### Added
- `GET /internal/autoscaling/{clusterName}/compute-types` serves a cluster's autoscaled types to its Go API, which pulls them at startup from Go API 2.22 on. The body is `{"owners": {...}}`, built by the same code as the `initAutoscaling` push. It answers 403 without a body unless the `X-Autoscaling-Token` header equals the new property `autoscaling_pull_token` (unset: always 403), and 404 for an unknown cluster
### Changed
- Deleting an autoscaled type pushes the cluster's full list to the Go API, as a change already did, so the Go API stops managing it; a failed push does not fail the deletion
### Fixed
- An administrator can change the role of a user who signed in through CAS. `PUT /api/user/{id}` accepts the bare CAS principal stored as username and email, and writes `username` or `email` only when the payload value is non-empty and differs from the stored one. Before, the save answered 400, and the only accepted payload overwrote the login identity, so the next CAS login silently created a second account without the role. Needs front 2.31.1

## 2.36.0
### Added
- Slurm clusters: administrators register a Slurm gateway (display name, technical name, endpoint, secret) under `admin/slurm-clusters` and bind it to a course on a CPU compute type. A student starting a bound course gets a session key from the gateway, passed to the Go API as `slurmApiContainerParams` (field 17). Only administrators list clusters and bind or change a course's cluster; a teacher's request that changes it answers 403. A course without a cluster starts as before. Needs the Go API and front with Slurm support
- New table `slurm_clusters` and nullable column `courses.slurm_cluster_id` (changeset 52)
- Cluster secrets are encrypted at rest (AES-256-GCM) with the key in `SLURM_SECRET_ENCRYPTION_KEY`, 32 random bytes in base64. Without the key the back starts, logs a warning and refuses to store a secret; `SLURM_SECRET_ENCRYPTION_REQUIRED=true` makes a missing key stop the start instead. Secrets are ASCII, at most 512 characters, and never returned by the API
- When the gateway cannot be reached, or the secret cannot be decrypted, the course starts without Slurm and the back logs an error
- A course can force the user its student container runs as, through `runUid` (`uid` or `uid:gid`, positive integers), stored in the new nullable column `courses.run_uid` (changeset 53) and sent to the Go API as `runUid` when the course uses the student volume. Empty, the default for every course, keeps the image's own user. Zero, `uid:0` and leading zeros are refused. Needs Go API with `runUid` (field 18) deployed first; an older Go API ignores the field

## 2.35.7
### Added
- A course can be deleted by anyone who can edit it, through `PUT .../{courseId}/mark-deleted`. Only its status changes, to `DELETED`: sessions, enrolments, permissions and running environments are kept. Needs front 2.30.9
- A deleted course is closed to everyone but administrators: nobody can start it, its link answers 410, external access is refused, and deleted courses are listed for administrators only. A course cannot be created or edited into `DELETED` directly
### Fixed
- Removing a user from a course now deletes the membership row; before, the row stayed and the user kept the course
### Rollback
- Before rolling back to an earlier version, run `UPDATE courses SET status='ARCHIVED' WHERE status='DELETED'`: an earlier back cannot load a course whose status is `DELETED`

## 2.35.6
### Added
- One back can drive several Go API clusters. A compute type belongs to a cluster, and a course launches, builds and saves on the cluster of its compute type. Needs Go API 2.20.3 and front 2.30.8
- On upgrade, a cluster named `default` is seeded from the former single Go API address
- Deployment session lists give the cluster of each session's course
### Changed
- Cluster names are unique. A cluster created, edited or deleted is used after a back restart, and a request to a cluster without a channel says so
### Fixed
- A launch or a log request answers 503 instead of 500 when the course's cluster cannot be reached or times out; other cluster errors still answer 500
- A save or admin container request that cannot be sent answers 503
- Creating a compute type with regions no longer fails with an error 500
- Deleting a compute type still used by a course or by a deployment worker answers 409 instead of 500
- A clean worker with no id, or with an id that does not exist, is refused with 400 and nothing is saved
- Deployment sessions and workers from another cluster are refused, and workers without a compute type follow their deployment's cluster

## 2.35.5
### Changed
- The image list can be sorted by the date of each image's latest build, whatever its status; images never built come last. Each image carries that date as `lastBuildOn`
### Fixed
- An image shared with a teacher through a permission is listed for that teacher, and an image shared with several people is listed once
- An OIDC, LTI or CAS login that sends no first or last name no longer fails. A new account takes the missing name from an address of the form `firstname.lastname@domain`, otherwise `John` / `Doe`; an existing account keeps its stored names, and a blank name never overwrites a stored one
- A CAS full name is split on any run of whitespace, with surrounding spaces ignored, so a badly spaced name no longer gives an empty or shifted first or last name, and an empty one no longer gives an error 500
- `TestSocketTest` no longer depends on outside websites: its cases are served by local HTTPS servers

## 2.35.4
### Changed
- Registering an LTI platform requires an administrator
- An LTI or magic link login can no longer open a session on an administrator account. The launch is refused before anything is written and sent to the front's `lti/refused` page. Administrator rights apply only to sessions opened through CAS or OIDC
- An LTI integration is identified by its issuer and client id together, at registration and at launch. A database constraint now makes that pair unique: the deployment fails at startup if a platform already holds duplicate pairs, and the error lists the rows to resolve by hand
### Fixed
- An LTI launch is checked against the issuer of the registered platform, its nonce can be used only once, and its required claims and redirect destination are validated before anything is written
- The full LTI launch token is no longer written to the debug log

## 2.35.3
### Fixed
- A lab can no longer be started in an archived course. The start request is refused with 403 and no service is created. Draft, test and ready courses start as before, and an environment already running is not stopped when the course is archived
- A course image that is not a valid Docker image reference is refused when the course is saved. A trailing space or an uppercase letter in the path used to be stored as typed, and every lab start of that course then failed. The value is still stored exactly as typed, with no silent trim

## 2.35.2
### Fixed
- A course whose `display_options` is empty in the database no longer makes the student course list fail. `GET /courses/joined` and `GET /courses-sessions/joined` answered 500 for every user enrolled in such a course, and the web interface showed that as having no courses at all
- Courses whose `display_options` was NULL or empty in the database are given an empty JSON document, and the column now defaults to one. The mapper already survived those rows; this removes them, so the repair no longer depends on a manual query being run against every platform after a deployment

## 2.35.1
### Fixed
- An environment that was already ready is no longer sent round the connection test again on every status response. It was marked as being checked, tested, marked ready and written to the activity log once a second for as long as the Go API watched it, which is what filled `activity_log_records`
- An environment keeps its place in the connection-test schedule until its test finishes, so a status response arriving mid-test no longer queues a second test for it with the retry counter starting again at zero

## 2.35.0
### Changed
- A compute type now holds several autoscaling resources, each with its own regions, in place of a single resource and one shared region list. Existing configurations are migrated into the new table. The autoscaling configuration sent over gRPC carries `instancesRegions` instead of `instanceType` and `regions`, so this release and the matching Go API release must be deployed in the same window

## 2.34.0
### Changed
- Environment logs are returned per task rather than as one block, each with its node, slot and start time, so a restarted environment reads as separate attempts. Served at `logs/{courseId}/tasks`; the previous `logs/{courseId}` text endpoint answers for one more release so an open browser tab keeps working, and is removed after that

### Added
- `go.app.max-inbound-message-size`, default 16 MiB, replaces gRPC's own 4 MiB default for responses from the Go API
- A log entry carries the reason its output could not be read, and the response reports how many older attempts were not read at all


## 2.33.0
### Added
- Course commands are validated against the `{{PORT['<port>']}}` placeholder grammar: matching quotes, a port between 1 and 65535 with no leading zeros, and a port the course declares. Malformed or unknown placeholders are rejected instead of reaching the container as literal text
- The `users.email` column carries a unique index, so two accounts can no longer share an address. The migration halts and applies nothing if duplicates are already present, naming the query that finds them

### Changed
- A login that matches more than one account answers 409 Conflict, instead of 500 or a misleading 401
- An account creation whose email collides with an existing account answers 409 Conflict
- User resolution during authentication goes through a single email-primary resolver shared by the CAS, LTI, OIDC and magic-link paths, so the same login always resolves to the same account
- The `enabled` column means "banned or not" and is no longer consulted when resolving which account a login belongs to

## 2.32.8
### Changed
- Saving and submitting student work is disabled: the saveData endpoint returns 403 unless `save.student-work.enabled` is true, which defaults to false

## 2.32.7
### Fixed
- Duplicate user rows created on magic-link and OIDC login

## 2.32.5
### Changed
- Return not found if content is disabled

## 2.32.4
### Added
- Content management
- customDisplayType in display_options
- Route to get active courses by user
- Possibility to sort by computed fields
- Number of recent users in admin course DTO

### Changed
- OTHER connection type to TCP

## 2.32.3
### Added
- Routes for load testing with basic auth
- Number of users field in course table
- Number of users that have an environment running by course

## 2.32.2
### Fixed
- Ports sent to the front can be outdated

## 2.32.1
### Added 
- Paths for which permissions will be set before container start

## 2.32.0
### Changed
- Determine whether to put courseId-<courseId> or shared-pool label on containers based on if there is a node in the swarm that has the courseId label

### Added 
- Paths for which permissions will be set before container start

### Fixed
- Handle deployments with no sessions attached

## 2.31.9
### Fixed
- Fixed infinite loader bug when accessing courses via magic link (null lastStartDate)

## 2.31.8
### Added 
- Route accessible for students to check if course requires GPU

### Fixed
- No lastStartDate update when joining course

### Changed
- User role in user dto is now roles to reflect the entity user having multiple roles eventually
- Ignore recent lastStartDate and fetch the previous one for user courses dto

## 2.31.7
### Changed
- Description field from VARCHAR to TEXT
- Wrapped existing descriptions in <p>...</p>

## 2.31.6
### Fixed
- Handling PENDING status when there is a no suitable node creation error

## 2.31.5
### Added
- Decode course search parameter
- Search by creator with search parameter
- Added title to sessions
- Added createdAt and lastStartDate to user courses + Migration script to prefill lastStartDate
- Handle external access by magic link to courses for which the option is activated

## 2.31.4
### Added
- New `visible` flag on `Course` entity and related DTOs; Liquibase migration added.

### Changed
- Reading permissions and course search now allow teachers to access courses marked as `visible`.

## 2.31.3
### Fixed
- Mark container status as **KO** as soon as a `creationError` is detected either in the initial `ContainerResponse` or in subsequent `ContainerStatusResponse` messages. This prevents environments from remaining stuck in `PENDING` when their creation has already failed.

## 2.31.2
### Added
- Add constraints to containers to run on specific resources (shared/reserved for the course)

## 2.31.1
### Added
- Add shutdown endpoint for DockerImageTestController

## 2.31.0
### Added
- Add container swarm state retrieval
- Add docker environment to deploy / dev the application

### Fixed
- Do not log user disabling if user is not disabled because it is the one we found earlier
- increase test http timeout

## 2.30.2
### Changed
- Added 502 to the list of error codes

## 2.30.1
- Fix remaining getEmail returning null, replace with getUsername

## 2.30.0
- Add email and enabbled fields in user CRUD
- Add email in generated JWT

## 2.29.0
### Added
- Add OIDC

## 2.28.2
### Fixed
- Test connection for HTTP using HTTP client instead of socket connection

## 2.28.1
### Fixed
- Fix default command in database

## 2.28.0
### Added
- Add hostname in ResponsePort and PortDto
- Add command to course
- Add storage backend configuration on compute type
- Add student volume on course CRUD

## 2.27.0
### Added
- deployment_enabled parameter in application.properties to activate/deactivate deployment related CRON jobs

## 2.26.0
### Changed
- Increase timeout for GPU containers regardless of idle config
- Drop usage of centralesupelec/cas-demo for local development

### Fixed
- Read key files as stream instead of file to allow reading from JAR

## 2.25.0
### Changed
- Prevent session editing if a deployment is set up

## 2.24.0
### Changed
- Expose deployments in courses list

### Fixed
- Fix courses and dockerimages list for owners

## 2.23.1
### Fixed
- Exclude relations from hashing in ComputeType

## 2.23.0
### Changed
- Upgrade to Java 17 and upgrade dependencies

## 2.22.0
### Added
- Retrieve Node IP once connection is successful through gRPC

## 2.21.2
### Changed
- Use client id (audience) instead of issuer to identify LTI tool deployment

## 2.21.1
### Added
- Add "skipped" status for deployments

## 2.21.0
### Added
- Support autoscaling across regions

## 2.20.0
### Added
- Log different kind of actions (login, container creation, etc. See [reference](src/main/java/fr/centralesupelec/thuv/activity_logging/model/LogAction.java))

### Fixed
- Fix synchronization problem in connection test

## 2.19.2
### Fixed
- Retrieve Terraform instances recursively

## 2.19.1
### Added
- Configure manually added nodes for autoscaling

## 2.19.0
### Added
- Specify compute type / owner for infra scheduled deployment

### Fixed
- Fix creating compute type with empty scaling data

## 2.18.1
### Fixed
- Do not try to fetch course if courseId is not a number
- Add possible grpc debug (for logging level debug and if `go.debug` application property is `true`)

## 2.18.0
### Added
- Add autoscaling config in compute types model. Config is sent to the Docker Microservice to start the crons for autoscaling
- Fix duplicate images in image list when images are shared to at least two people
- Increase connection timeout to ~30minutes for courses on compute types with GPU and no idle worker

## 2.17.1
### Fixes
- Add missing migration

## 2.17.0
### Added
- Add settings to schedule automatic shutdown and warning before shutdown of environments
- Store compute types in database

### Changed
- Store email case-insensitive

### Fixes
- Bad SQL query in image retrieval

## 2.16.1
### Changed
- Remove only services for sessions of cleaned courses

## 2.16.0
### Added
- Allow students to shutdown container

## 2.15.0
### Added
- Allow to start deployment manually
- Add selector for workload type : CPU / GPU / GPU on DGX

## 2.14.0
### Added
- Add createdOn on DockerImage
- Add pagination and filter for DockerImageList
- Add documentation to generate key
- Modify local `application.properties` to take keys from `resources`


## 2.13.1
### Fixes
- Fix deployment update time, taking into account deployment start date before now

## 2.13.0
### Added
- Add LTI integration with register/init/launch paths

## 2.12.0
### Added
- Allow downloading context archive

## 2.11.0
### Added
- Add pagination for course
- Display only one time user if they have multiple roles

## 2.10.0
### Added
- Add description on deployment

## 2.9.1
### Fix
- Fix log4j version

## 2.9.0
### Added
- Add CRUD in order to add users

## 2.8.0
### Added
- Send mail in case of error during the deployment

## 2.7.0
### Added
- Add a route to get logs

## 2.6.0
### Added
- Add permission table to store course and docker image permission

## 2.5.2
### Fixed
- Add pagination for deployment status

## 2.5.1
### Fixed
- `joined` course return course with sessions

## 2.5.0
### Added
- Keep login

## 2.4.0
### Added
- Add custom form for course display

## 2.3.0
### Added
- Add Auto scale up feature

## 2.2.1
### Fixed
- Add course status
- Add boolean to submit student work
- Add pattern validation for course title
- Add pattern validation for docker image name

## 2.2.0
### Added
- Add session in courses
- Return session to student
- Verify that user can ask for a container for a session

## 2.1.0
### Fixed
- `lastSaveDate` is now format by front instead of back

### Added
- Add `createdOn` and `updatedOn` date on Courses


## 2.0.1
### Fixed
- Add default value to `requiredToAccessContainer` port value
- Fix send `SaveDataInformation` with null `lastSaveDate` trigger `NullPointerException`

## 2.0.0
### Breaking Change
- Change API to use new front

### Changed
- Wait for connection before sending data to student
- Pass email when saving data

## 1.8.1
### Fixed
- Fix ports editing

## 1.8.0
### Added
- Received build lo from go and store it

### Changed
- Handle multiple ports for course and docker images

## 1.7.4
### Fix
- Replace `\r\n` by `\n` and remove `\r` in DockerFile and WrapperScript

## 1.7.3
### Changed
- Add liquibase migration

## 1.7.2
### Changed
- Send map containing userId and email for an admin containerDto request

## 1.7.1
### Fixed
- Fix sentry handler

## 1.7.0
### Changed
- Allow to configure ressource limit by course

## 1.6.1
### Fixes
- Send workdir size when saving data to initialize the volume at the correct size
- Create service for grpc request, each service handle a lock to have only one request at a time on the async stub

## 1.6.0
### Added
- Add possibility for admin users of building and testing docker image

## 1.5.1
### Fixed
- bad cascade preventing joining course

## 1.5.0
### Changed
- Admin Role now allows to show and edit all courses
- `/courses/` endpoint retrieves all courses and is allowed only for Admins. Former `/courses/` is now at `/courses/joined`, to retrieve courses joined by the current user.

### Fixed
- Cascade Remove has been removed from Course Model, enabling course deletion
- Move injection in constructor
- Do not pass User in the `UserDetails`
- Rewrite `CourseController` request to simplify reading
- Use loombok to simplify Data class

### Added
- A Teacher Role has been added, with the previous permissions of Admin Role : create a new course, show and edit courses created by oneself
- Add `saveData` endpoint to snapshot an existing containerDto volume, using new `saveData` GRPC method
- Add `initAdminContainer` and `getAdminContainer` endpoints to create a containerDto with a file browser against student submissions, using new `getAdminContainer` GRPC method

## 1.4.0
### Added
- Save student workdir in Ceph
