# Branding

Workflow can carry your organisation's name, logo and colour instead of its own, and each
project can have a logo and colour too. A service desk's help centre uses its project's look, so
an HR desk and an IT desk can look different to the people who raise requests in them.

| | Set by | Where it shows |
|---|---|---|
| **Name**, **logo**, **colour**, **sign-in message** | an organisation admin, Administration → Branding | the whole site, the sign-in pages and every email |
| A project's **logo** and **colour** | a project admin, Project settings → General → Appearance | the project's tile wherever projects are listed; for a service desk, its help centre and the emails it sends |
| A desk's **banner heading** | a project admin, Project settings → Help centre | the top of that desk's help centre page |

## The site

Administration → Branding:

- **Name**: what the site is called in the sidebar, the browser tab, the sign-in pages, the
  help centre and emails (subjects such as "You're invited to …", the header and the footer).
  Up to 40 characters. Left empty, the site is called *Workflow* and emails are signed with the
  display name of `WFM_SMTP_FROM`, as before. The address emails come from is still
  `WFM_SMTP_FROM`.
- **Logo**: shown beside the name in the sidebar and the help centre, on the sign-in pages, as
  the browser tab's icon and at the top of emails.
- **Colour**: buttons, links, the selected item in menus and other highlights, in the app, the
  help centre and emails. Write it as `#rrggbb` or use the picker. Left empty, the default blue
  is used.
- **Sign-in message**: a line or two under the sign-in form, up to 500 characters: a welcome,
  who to ask for access, or a notice your organisation requires. It is shown as plain text to
  anyone who opens the sign-in page, so don't put anything private in it.

Changes apply to everyone on their next page load. The name, logo and colour are public: the
sign-in page has to show them before anyone has signed in.

### Colours stay readable

You choose one colour; Workflow keeps text readable with it. Where your colour would not have
enough contrast (4.5:1, the WCAG AA level for text) against the page it is on, a darker shade of
it is used on the light theme and a lighter one on the dark theme, and button text is black or
white, whichever reads better. A mid-tone brand colour is used as it is; a very pale or very
dark one is adjusted on one of the themes. Emails get the same treatment for mail apps' light
and dark modes.

### Logos

PNG, JPEG, GIF or WebP, up to 512 KB. SVG files are not accepted, because an SVG can carry
scripts. A square or wide image on a transparent background works best, and it has to read on
both the light and the dark theme, since the same image is used for both.

Logos are stored in the database (nothing to mount or back up separately) and are served
publicly at an unguessable address, so that sign-in pages can show them. Replacing or removing a
logo deletes the old image.

**In emails** the logo travels inside each message, as a small PNG made from what you uploaded
(at most 56 pixels high, a few kilobytes), not as a link to this server. So it shows on an
install that the internet cannot reach, in mail apps that draw no WebP, and without the reader
having to allow remote images. An animated GIF sends its first frame. If no picture can be made
of the file, emails write the name instead.

## Projects

Project settings → General → **Appearance** (project admins):

- **Logo**: replaces the coloured tile with the project's key wherever projects are listed: the
  sidebar, the projects page, pickers.
- **Colour**: the colour of that tile when there is no logo. Left empty, the tile keeps its
  automatic colour.

Inside a project the buttons and links keep the site's colour, so the app looks the same
wherever you are. An archived project's appearance can't be changed.

### Help centres

A service desk's help centre takes its project's look, for everyone who raises requests there:

- The desk's page, its request forms, its requests and its sign-up page use the **project's
  colour** for buttons, links and highlights, and show the **project's logo**. A desk without
  its own colour or logo uses the site's.
- The desk's page opens with a banner in that colour. **Banner heading** (Project settings →
  Help centre, up to 120 characters) is the welcome written across it, such as *How can the
  People team help?*; left empty, the banner shows the desk's name.
- The **emails a desk sends** to the people it supports (invitations, request received, replies,
  status changes, approvals) carry the project's logo and colour.
- The help centre's front page, where every desk is listed, and the profile page use the site's
  look, with each desk shown by its own logo.

See [service-desk.md](service-desk.md#the-help-centre) for the help centre itself.

## API

| | |
|---|---|
| `GET /api/v1/branding` | name, colour, logo address and sign-in message; needs no sign-in |
| `PATCH /api/v1/admin/branding` | `productName`, `color`, `loginMessage`; an empty string goes back to the default. Organisation admins |
| `PUT`, `DELETE /api/v1/admin/branding/logo` | upload (multipart, field `file`) or remove the site's logo |
| `PATCH /api/v1/projects/{key}` | `color` |
| `PUT`, `DELETE /api/v1/projects/{key}/logo` | upload or remove a project's logo. Project admins |
| `PATCH /api/v1/projects/{key}/service-desk` | `portalHeading` |

Projects and help-centre desks come back with `color` and `logoUrl` where they are set. Changes
are in the audit log as `branding.update`, `branding.logo`, `project.color` and `project.logo`.

## Limits

- One logo for both themes, and no separate favicon or email logo (emails carry a small copy of
  the same one).
- The colour is a single accent; fonts, backgrounds and the layout are not configurable, and
  there is no custom CSS.
- Sign-in pages of an external identity provider (OIDC, SAML) are that provider's to brand.
