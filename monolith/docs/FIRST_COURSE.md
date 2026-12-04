# Your first course

Done after [GETTING_STARTED.md](GETTING_STARTED.md) step 6: you are an administrator and
`make test` ended in `M3 GREEN`. About 10 minutes.

## 1. Open the administration panel

Open the site (`make urls` prints the address) and sign in with your account from step 4 of
GETTING_STARTED.md.
The administration panel is behind the **shield icon** at the top right of the page.

## 2. Create the course

In the panel: **Courses**, then **Create a course**. The form has two steps. Click a step's
name at the top of the form to move between them.

Step **General information**:

| Field | What to put |
| --- | --- |
| Title, description | What your students will see |
| Course status | `READY` |
| Sessions | **Add a session**: a title, the student count, a **Start date** and an **End date**. For this first try, start today and end in a few days. Leave **Block connection before start date** unchecked |

If a **Missing deployment / Ask for deployment** notice appears under the session, ignore it: it
asks support for extra servers, and your installation does not need any.

Step **Technical information**:

| Field | What to put |
| --- | --- |
| Docker image | `nginx:alpine` for this first try |
| Ports | **Add a port**: a title (for example `Web`), the connection type HTTP, and `80` as the port to expose |
| Command | Empty it. It comes pre-filled, and `nginx:alpine` does not use it |

Then **Create the course**. It appears in the course list.

## 3. Send the invitation link to your students

Each student needs an account first: add them to the list in step 4 of GETTING_STARTED.md and
run `make install` again.

Then, in the course list, use **Copy invitation link** on your course and send that link to
your students (mail, your course page).

## 4. What a student does

1. Opens the invitation link and signs in with their account. The course opens and their
   environment starts by itself.
2. Clicks **Connect to the interface** once the environment is ready.

A student who comes back later without the link finds the course under **Planned** up to and
including the session's start day, and under **Previously used** after that. They click
**Request an environment** if no environment is running.

With `nginx:alpine`, the page that opens says "Welcome to nginx!". That means everything
works: the student has their own environment at its own address.

Try it yourself with a student account (for example `student01` from GETTING_STARTED.md) before
you give the link to a class.
