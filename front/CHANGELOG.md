# Changelog
All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](http://keepachangelog.com/en/1.0.0/)
and this project adheres to [Semantic Versioning](http://semver.org/spec/v2.0.0.html).

## 2.33.0
### Added
- A "Copy" button in the environment log dialog copies the log as plain text, in the interface language, and shows a confirmation: the environment name, the image, the number of omitted tasks when there are some, and for each task its header with the date as the API sent it, a truncation or read error notice when it has one, and its log
- A Stop button on each build in progress (status `BUILDING`) in the build list of an image, shown to administrators and to users who can edit the image or created it. It asks the back to stop the build, shows a success or an error message, and reloads the list, so a build that had already finished shows its real status. Needs back 2.39.0 and Go API 2.24.0
### Changed
- The session no longer ends one day after sign-in but follows the back's sliding token: the fresh token sent back in the `X-Refreshed-Token` header of an answer (any answer but a 401) replaces the held one when it belongs to the same account and expires later, so a late or out-of-order answer changes nothing. The fresh token is kept in memory only: local storage keeps the token written at sign-in, so another tab never writes back a session the user signed out of, and a page reload goes back to the stored token. Needs back 2.39.0
- Signing out now first asks the back to end the session (`POST auth/logout`, with the token the tab holds), which refuses every token of the account issued before, in every tab and on every device. The wait is limited to 3 seconds: a slow or failed call never keeps the user signed in. Needs back 2.39.0
- The deployment list loads one page of 25 deployments at a time from the back, with a paginator under the table, instead of the whole list; deleting a deployment reloads the page shown. A failed page request keeps the rows shown and puts the paginator back on their page. Needs back 2.39.0
### Fixed
- The student dashboard no longer logs "Failed to load welome content" (typo included) in the browser console when no welcome text exists: a 404 on the welcome content leaves the area empty and logs nothing. Other errors are still logged, spelled "welcome"

## 2.32.0
### Added
- A "Cut internet access (exam)" checkbox in the course technical form, off by default, shown when `config.js` sets `no_internet_enabled: true` (a platform whose Go API has an internal overlay), and also for a course that already has it on, so it can be cleared. The form refuses what the back would refuse with a 400 that carries no reason: no HTTP port, a required port that is not HTTP, a port variable in the command. Needs back with `noInternet` and Go API with `CaddyInternalNetwork`
- The content block `login-announcement`, once an administrator enables it from the content admin page, is shown in a grey box on the login page, to visitors not logged in, and above the student environment list. Meant for a holiday closure notice; there is no date-based switch. Both pages read it as a visitor not logged in, without the session token. Disabled, absent, or refused by an older back, nothing is shown. Needs back with the public `login-announcement` block
### Changed
- The login card grows to fit its content instead of keeping a fixed height
- On the lab page, a port with no published port and no hostname (the SSH or TCP ports of a lab without internet) shows no connection guide instead of one pointing at port 0
- The web access button's tooltip shows the address the button opens (the lab's hostname when it has one) instead of the IP and published port
### Fixed
- A missing, zero or invalid `polling_interval_in_milliseconds` in `config.js` no longer makes the course list poll `/courses/active` with no pause (about 250 requests per second per open page, measured on a monolith install); it falls back to 30 s. A numeric string is accepted.
- A user whose computer clock is wrong stays signed in. The front no longer decides that the session has expired by comparing the token's expiry date with the browser clock: a held token counts until the back refuses it with a 401, and that 401 ends the session. A 401 ends it only when the request carried the token held at that moment, so an answer to an older token, or a poll sent without a token after a sign-out, changes nothing. The user then lands on the login page, which brings them back to the page they were on, without the LTI `idtoken` (it would load the refused token again after the new sign-in). At startup and on a course access link, only the token is dropped and the page shows its own form

## 2.31.1
### Fixed
- An administrator can save the edit form of a user who signed in through CAS, whose email is the bare CAS principal (for example `casteacher`): the form no longer requires an email address format there, so changing the role enables Save, and the stored username and email are sent back unchanged. The email stays required. Needs back 2.37.0

## 2.31.0
### Added
- Slurm clusters: administrators manage Slurm gateways (display name, technical name, endpoint, secret) in a new admin page, and bind one to a course on a CPU compute type from the course form. The secret is write-only: required on creation, left blank on edit to keep it. Teachers do not see the cluster selector, and a duplicated course starts without a cluster. Needs the back with Slurm support
- A "Run the container as" field (`uid` or `uid:gid`) under the student volume settings of the course technical form, empty by default, with a warning that the volume files are given to that user at every start. Needs back with `runUid`

## 2.30.9
### Added
- A Delete button on the course edit page, after a confirmation, marks the course deleted. Administrators can filter the course list on deleted courses, and opening the link of a deleted course says it is no longer available. Needs back 2.35.7
- Optional `start_response_timeout_in_seconds` in `config.js`: how long the start screen waits for the answer to a start request, 420 seconds by default
### Fixed
- A failed or unanswered environment start no longer loads forever: the start screen shows the startup error with its technical detail and offers to retry. Needs Go API 2.20.4
- Recovery starts are bounded, with one request outstanding at a time

## 2.30.8
### Added
- Clusters: administrators manage the Go API clusters, and compute types, courses and deployments are tied to one. The cluster form says that changes apply after a back restart. Needs back 2.35.6
### Fixed
- Teachers see the basic cluster information their course pages need
- The image picked in the course form is kept in the form
- A build with no cluster leaves the course without a cluster restriction
- A deployment offers only the sessions of its cluster, and the selected sessions are reconciled when the list arrives

## 2.30.7
### Added
- New optional configuration key `support_email`. When a CAS or OIDC sign-in fails, the user is sent back to the sign-in page, without automatic sign-in, with a message asking to contact that address, or IT support in general when the key is not set
### Changed
- The course image picker lists the 50 images most recently built, newest first, each with the date of its latest build. Needs back 2.35.5
### Fixed
- A failed OIDC sign-in, such as a stale or replayed callback, now shows the sign-in error message instead of failing silently on `/loginAccept`
- An environment whose task is running but whose connection test has not passed yet now keeps its progress display. It used to switch to the "could not start" panel and stop checking, so the panel stayed until the page was reloaded even though the environment came up a moment later

## 2.30.6
### Added
- A page at `lti/refused` tells an administrator whose launch from the course platform was refused to sign in to the platform directly, in French and English. It opens outside the administration layout, since a refused launch has no session

## 2.30.5
### Fixed
- Dates typed in the course administration forms are read as day/month/year. The course administration module provided its own native date adapter, which shadowed the application's French one and read typed dates as month/day/year
- The course form checks that the course image is a valid Docker image reference before saving, so a trailing space or an uppercase letter in the path is shown as an error instead of being saved
- The "ask for a session change" link opens a mail whose subject and body are translated in the interface language, with the page link in the body. It pointed at the wrong translation keys
- Every course in the teacher's course list shows the play button, including courses the teacher can only read. Editing stays limited to editors, creators and administrators
- When the course list or the session list fails to load, the dashboard shows a banner asking the user to try again later. It used to show "No courses available", as if the user had no courses

## 2.30.4
### Fixed
- The Docker image is built from package-lock.json. It was built with npm install, which ignores the lockfile and re-resolves every version range on build day, so two builds of the same release could ship different dependency trees. One such resolution produced an image whose Angular build failed while the container kept answering, and the site served 404 with every health check green


## 2.30.3
### Changed
- The course form no longer explains that submitting student work is retired on the platform. The submission checkbox is simply absent, and the work volume, its size and its mount path stay where they were

## 2.30.2
### Fixed
- Starting an environment from the dashboard button connects to its interface again when there is a single connection button, as arriving through a course link already did. Loading the dashboard still connects to nothing

## 2.30.1
### Fixed
- The per environment work volume, its size and its mount path are configurable again on platforms where saving student work is disabled. Only the submission that the save used to feed is withheld
- The save button, the "access students' work" admin action and the submission checkbox are withheld on platforms where saving student work is disabled, instead of being offered and then refused by the back end

### Changed
- The work volume checkbox and its path field are labelled as a volume rather than as a save

## 2.30.0
### Changed
- The compute type form takes several autoscaling resources, each with its own regions, as rows, in place of a single resource and one region list

## 2.29.0
### Changed
- Show logs by node, and show the environment and image names in the log dialog
- The log dialog lists each attempt of an environment in order, under a header naming its node, attempt number and start time, instead of one block per node. It reads the new `logs/{courseId}/tasks` endpoint, says when output was truncated, and shows the image without its registry host
- Every label in the log dialog is translated, including the close button and the heading, which were hardcoded French
- The log dialog says when an attempt's output could not be read, and how many older attempts were not read at all, instead of showing either as empty

### Fixed
- Loading the dashboard no longer starts an environment nor connects to one. An environment that is already running has its panel opened and its details displayed, and a browser tab is opened only when the student asks for the environment on the page or arrives through a course link. The launch parameter is removed from the address once it has been carried out, so reloading the page does nothing
- A course with both a past and a future session is listed once, under the planified environments, instead of appearing in both lists and polling itself twice
- When the state of an environment cannot be read, the panel tries again a bounded number of times and then says so and offers to try again, instead of re-issuing a creation request every three seconds without end. A refusal from the back end stops it at once

## 2.28.22
### Fixed
- A login button, tooltip or information link whose title has no entry for the current language falls back to another language instead of rendering an empty label, and a title still declared as a plain string, as on a platform provisioned before the i18n migration, is displayed as it stands

## 2.28.21
### Added
- The course form reports an invalid `{{PORT['<port>']}}` placeholder in a command before saving: mismatched quotes, a port outside 1 to 65535, a leading zero, or a port the course does not declare. The grammar matches the back end's, so a command the form accepts is a command the back end accepts

### Changed
- The production build fails when the bundle or a component stylesheet exceeds its size budget, instead of only warning
- Template diagnostics are errors rather than warnings, so a message containing the word Error no longer leaves the job green. The nine existing occurrences are fixed
- The toolchain is Node 22 everywhere, in `.nvmrc`, lint, tests, build and the development image, and the installation instructions match it. Install with plain `npm ci`

### Fixed
- The test suite actually runs: an uncompilable spec no longer silently reduces it to zero tests, and an empty run fails the job

## 2.28.20
### Changed
- Hide the save and submit student work options when the platform has them disabled

## 2.28.19
### Added
- Multi language support (French and English)
- ID column in users list

### Changed
- Edit course button placement

### Fixed
- i18n typos and a key mismatch between en.json and fr.json

## 2.28.17
### Changed
- Redirect to homepage if content is deactivated

## 2.28.16
### Added
- Content management
- Custom display types BUTTON (default) + TEXT (with Lexical)
- Poll for active courses to update shell display accordingly
- Sorting on computed fields
- Edit course button in environment view
- Number of recent users column in courses list
- Logs text next to the logs button

### Changed
- OTHER connection type to TCP + its display

## 2.28.15
### Added
- Number of users column in course list view
- Number of users that have a running environment by course in course list view

## 2.28.14
### Added
- Auto click connection button if certain conditions are met

## 2.28.13
### Fixed
- Redirect to homepage on /loginAccept

## 2.28.12
### Fixed
- Planified sessions order

## 2.28.11
### Fixed
- Missing planified sessions

## 2.28.10
### Fixed
- Planified sessions display condition

## 2.28.9
### Added
- UID in course
- Auto-redirect to /shell if already logged in
- Filter ended sessions from planified section + sort planified sessions by start date

## 2.28.8
### Fixed
- Fixed typo

## 2.28.7
### Changed
- Handle multiple roles for users
- Course list layout

### Fixed
- Use dedicated endpoint accessible by students to know if a course needs GPU or not, instead of using on admin endpoint.

## 2.28.6
### Changed
- Upgraded Angular from v13 to v14
- Retry getting container status if an error is encountered

### Added
- Lexical WYSIWYG editor to edit course description field

## 2.28.5
### Added
- Added app name variable
- Added documentation link in the header
- Added session title
- Possibilty to activate external accounts to access a course by asking for a magic link

### Fixed
- Encode search string in courses search
- Redirect to homepage and show error message if join token is invalid

### Changed
- Student home page layout
- Keep only the environment's user redirect buttons if the URL has user redirect parameter

## 2.28.4
### Added
- "Visible to all teachers" option in the General Information step with a warning banner.
- "Duplicate course" action available from course list and form (opens the creation page pre-filled).
- Dropdown menu (ellipsis icon) for course actions on small viewports.

## 2.28.3
### Added
- Support of hyphenated placeholder `USER-REDIRECT` in URL templates.
- Allow default value syntax for `USER_REDIRECT` / `USER-REDIRECT` (e.g. `{{USER_REDIRECT:?}}` or `{{USER_REDIRECT:myDefault}}`) which is used when no redirect string is provided.

## 2.28.2
### Fixed
- Improve test environment loader in build image section to stop only when container is available.

### Added
- Add Shutdown button for test environment

## 2.28.1
### Added
- Add a information and contact button on the login page
- Add size of the login page card dynamically change depending on the number of elements
- Add message with link to doc when no courses

## 2.28.0
### Added
- Add container swarm state and a progress bar for container startup
- Add a button to delete a container if it is KO
- Add docker environment to deploy / dev the application

## 2.27.3
### Added
- Add possibilty to add a string to the join link that is added to the container's URL
## 2.27.2
### Changed
- Logic of shown session for a course

## 2.27.1
### Fixed
- Improve wording when environment does not start

## 2.27.0
### Added
- Add fields username / enabled in user CRUD

## 2.26.0
### Added
- Add OIDC
- Remove CS specific wording

## 2.25.0
### Added
- Redirect to containers through reverse proxy
- Can add a custom command to a course
- Add storage backend configuration on compute type
- Add student volume on course CRUD

## 2.24.6
### Fixed
- Hide autoscaling column when deployment_enabled is false

## 2.24.5
### Added
- deployement_enabled parameter to show/hide deployment related settings

## 2.24.4
### Added
- Automatically start environment when joining a session if computeType is not GPU

## 2.24.3
### Added
- Build ID column to list of image builds

### Fixed
- No builds message while loading image builds

## 2.24.2
### Fixed
- Redirect immediately to CAS
- Keep history of wether port should be displayed when a new image is selected in course edit form
- Fix USER/USERNAME templating in link preview
- Hide empty list message during loading of images

## 2.24.1
### Fixed
- Make the sessions form responsive

## 2.24.0
### Added
- Add link to join link from admin courses list and redirect to available session from join link 

## 2.23.0
### Changed
- Prevent session editing if a deployment is set up

## 2.22.0
### Changed
- Display an alert on course edit page if no deployment is scheduled

## 2.21.0
### Changed
- Change course lists page: change  buttons layout
- Update course lists button in side menu

## 2.20.1
### Fixed
- fix collapsible admin container row
- hide button to restart env in student view

## 2.20.0
### Added
- Configure default load for scheduled deployments

### Fixed
- Add "skipped" status for deployments

## 2.19.0
### Added
- Support autoscaling across regions

## 2.18.2
### Fixed
- Delay deletion at container start

## 2.18.1
### Added
- Configure manually added nodes for autoscaling

## 2.18.0
### Added
- Specify compute type for infra scheduled deployment

## 2.17.1
### Fixed
- memory leak due to timeout if container creation is blocked

## 2.17.0
### Added
- Add scaling configuration in compute types CRUD

## 2.16.0
### Added
- Add settings for automatic shutdown
- CRUD for compute types

### Changed
- Hide auto shutdown toggle

## 2.15.1
### Changed
- Change wording on container connection timeout

## 2.15.0
### Added
- Add button allowing students to shutdown a container

## 2.14.0
### Added
- Add selector for workload type : CPU / GPU / GPU on DGX
- Add search field on docker image list
- Add sort on docker image list
- Add creation date on docker image
- Default sort is createdOn desc
- Display resources on deployment list
- Add button to launch deployment manually

## 2.13.1
### Fix
- Truncate pipe no longer crash when the element is null

## 2.13.0
### Added
- Add lti course choosing

## 2.12.0
### Added
- Add idtoken param in shell path to authenticate with existing jwt
- Add secured LTI register page

## 2.11.0
### Added
- Allow downloading context archive

## 2.10.0
### Added
- Update course list: add pagination and filtering and sortering
- Reload page when student can ask access for a activity

## 2.9.0
### Added
- Add description on deployment

## 2.8.0
### Added
- Add an interface to administrate users

## 2.7.0
### Added
- Add a button to see service logs when asking for a container

## 2.6.0
### Added
- Add course and docker image view, edit and creator permission

## 2.5.1
### Fixed
- Fix display shell with all course

## 2.5.0
### Added
- Add paginator for deployment status
- Do not display midnight hour for students

## 2.4.2
### Fixed
- Use `date-fns` module
- Fix date picker: inverting month and day when writing date manually

## 2.4.1
### Fixed
- Display all course to student if there is no upcoming course

## 2.4.0
### Added
- Add custom form container

## 2.3.0
### Added
- Add Auto scale up feature

## 2.2.1
### Fixed
- Add course status
- Add boolean to submit student work
- Add pattern validation for course title
- Add pattern validation for docker image name
- Fix docker build status when empty array

## 2.2.0
### Added
- Add session in courses
- Display session to the user
- Add a button to create a course from a docker image
