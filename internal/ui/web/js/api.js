// Client for the admin API. Errors are thrown as ApiError and carry the response.
(function () {
  'use strict';
  const C = window.Camus;
  const { encPath, i18n, t, tn } = C;

  // The server's messages are English. The known ones get the wording of this interface, in its language; the rest
  // stays as it is.
  const quoted = (m) => m.replace(/^"(.*)"$/, '$1');
  // the end of a list of pages the server cut short ("a, b and 3 more", see listed in migrate.go)
  const morePages = (list) =>
    list.replace(/ and (\d+) more$/, (_, n) => ' ' + tn(Number(n), 'and {n} more page', 'and {n} more pages'));
  const MESSAGES = [
    // the catalog: why installing asks first, and why it fails (catalog_api.go)
    [
      /^the version installed \((.+)\) was installed by hand, not from a catalog$/,
      (m) => t('The version installed ({version}) was installed by hand, not from a catalog.', { version: m[1] }),
    ],
    [
      /^the version installed \((.+)\) came from the catalog (.+)$/,
      (m) => t('The version installed ({version}) came from the catalog {catalog}.', { version: m[1], catalog: m[2] }),
    ],
    [
      /^where the version installed came from cannot be read: (.*)$/,
      (m) => t('Where the version installed came from cannot be read: {error}', { error: m[1] }),
    ],
    [
      /^(\S+) is older than the version installed, (.+)$/,
      (m) => t('{version} is older than the version installed ({installed}).', { version: m[1], installed: m[2] }),
    ],
    [
      /^files were changed by hand since it was installed: (.+)$/,
      (m) => t('Files were changed by hand since it was installed: {files}', { files: m[1] }),
    ],
    [
      /^switching a version on against its catalog needs a reason$/,
      () => t('Switching a version on against its catalog needs a reason.'),
    ],
    [
      /^the catalog (\S+) did not switch off the (\S+) (\S+) (\S+)$/,
      (match) =>
        t('The catalog {catalog} did not switch off {name} {version}.', {
          catalog: match[1],
          name: match[3],
          version: match[4],
        }),
    ],
    [/^no catalog switches versions off here$/, () => t('No catalog switches versions off here.')],
    [
      /^(\S+) (\S+) was withdrawn: (.*)$/,
      (m) => t('{name} {version} was withdrawn: {reason}', { name: m[1], version: m[2], reason: m[3] }),
    ],
    [
      /^the package is not for this version of Camus: (\S+) (\S+) is for Camus (.+), this is (.+)$/,
      (m) =>
        t('{name} {version} is for Camus {range}; this is {camus}.', {
          name: m[1],
          version: m[2],
          range: m[3],
          camus: m[4],
        }),
    ],
    [
      /^the AI review of (\S+) (\S+) found (\d+) grave findings/,
      (m) =>
        C.tn(
          Number(m[3]),
          'The AI review of {name} {version} found {n} grave finding. Look at it in the catalog first.',
          'The AI review of {name} {version} found {n} grave findings. Look at them in the catalog first.',
          { name: m[1], version: m[2] },
        ),
    ],
    [
      /^the package holds more code than a review reads: it takes (\d+) requests of about \d+ characters, at most (\d+)$/,
      (m) =>
        t('The package holds more code than a review reads: it would take {count} requests, at most {max}.', {
          count: m[1],
          max: m[2],
        }),
    ],
    [
      /^(\S+) is new in the catalog (\S+): it is offered as an update only from (\S+), after the minimum age/,
      (match) =>
        t(
          '{version} is new in the catalog {catalog}: it is offered as an update only from {date}, so that the catalog can withdraw it before it spreads.',
          {
            version: match[1],
            catalog: match[2],
            date: C.fmtDate(match[3]),
          },
        ),
    ],
    [
      /^the catalog (\S+) now offers (\S+) (\S+) as another package than the one shown/,
      (match) =>
        t(
          'The catalog {catalog} now offers {name} {version} as another package than the one shown. Look at it again.',
          {
            catalog: match[1],
            name: match[2],
            version: match[3],
          },
        ),
    ],
    [/^the catalog cannot be reached: (.*)$/, (m) => t('The catalog cannot be reached: {error}', { error: m[1] })],
    [
      /^the package cannot be downloaded: (.*)$/,
      (m) => t('The package cannot be downloaded: {error}', { error: m[1] }),
    ],
    [
      /^the (extension|theme) (\S+) is used by (.+); choose another first$/,
      (m) => t('“{name}” is used by {sites}; choose another there first.', { name: m[2], sites: m[3] }),
    ],
    // uploads, archives and the storage of a site (upload.go, zip_api.go)
    [/^file type not allowed: (.*)$/, (m) => t('This file type is not allowed: {ext}.', { ext: m[1] })],
    [/^upload exceeds (.+)$/, (m) => t('The file is larger than {size}.', { size: m[1] })],
    [/^larger than (.+)$/, (m) => t('Larger than {size}.', { size: m[1] })],
    [/^the archive exceeds (.+)$/, (m) => t('The archive is larger than {size}.', { size: m[1] })],
    [/^this is no ZIP archive$/, () => t('This is no ZIP archive.')],
    [/^the HEIC photo cannot be converted/, () => t('This HEIC photo cannot be converted.')],
    [/^empty file$/, () => t('The file is empty.')],
    [/^content looks like HTML/, () => t('The file looks like a web page and is not accepted.')],
    [
      /^content \((.+)\) does not match the file extension (.+)$/,
      (m) => t('The content does not fit the ending {ext}.', { ext: m[2] }),
    ],
    [/^SVG contains scripts or event handlers$/, () => t('The SVG contains scripts and is not accepted.')],
    [
      /^path segments must not start with/,
      () => t('Names starting with a dot or an underscore are never public and are not accepted.'),
    ],
    [/^this file is there already: (.+)$/, (m) => t('This file is there already: {ref}.', { ref: m[1] })],
    [
      /^the quota of (\S+) is used up: (.+) of (.+) are taken, the file has (.+)$/,
      (m) =>
        t('The storage of “{site}” is full: {used} of {quota} are taken, the file has {size}.', {
          site: m[1],
          used: m[2],
          quota: m[3],
          size: m[4],
        }),
    ],
    [
      /^(?:site \S+: )?invalid quota "(.*)" \(/,
      (m) => t('“{quota}” is no size: write it like 500MB or 5GB.', { quota: m[1] }),
    ],
    // the prefix of the functions of the live server on the hosts of a site (site/functions.go)
    [
      /^(?:site \S+: )?invalid functions_prefix "(.*)" \(/,
      (m) => t('“{prefix}” is no path for the functions: write a folder such as /-/ or /_site/.', { prefix: m[1] }),
    ],
    [
      /^(?:site \S+: )?functions_prefix (\S+): \S+ is taken already/,
      (m) =>
        t('{prefix} is taken already, by the editorial server, the library or the files of the theme.', {
          prefix: m[1],
        }),
    ],
    [
      /^(?:site \S+: )?functions_prefix (\S+): \S+ is the folder of the pages in a language/,
      (m) => t('{prefix} is the folder of a language of the site.', { prefix: m[1] }),
    ],
    [
      /^functions_prefix (\S+) would hide (.+): move it elsewhere first$/,
      (m) => t('The path {prefix} would hide {path}: move it elsewhere first.', { prefix: m[1], path: m[2] }),
    ],
    [
      /^the live server has the functions of the site there \(functions_prefix\), so no page or file can lie there: (.+)$/,
      (m) =>
        t('No page or file can lie at {path}: the live server has the functions of the site there.', { path: m[1] }),
    ],
    // the image editor (imageedit_api.go)
    [/^invalid edit: the part must lie in the image/, () => t('The part must lie in the image.')],
    [/^invalid edit: the size must be between/, () => t('The new image can be at most as large as the part.')],
    [
      /^invalid edit: .* does not keep the proportions/,
      () => t('Width and height must keep the proportions of the part.'),
    ],
    [/^a (\S+) image ends in (.+)$/, (m) => t('A {format} image ends in {ext}.', { format: m[1], ext: m[2] })],
    [/^image cannot be converted: .*pixel limit$/, () => t('The image is too large to be edited.')],
    [
      /^only JPEG, PNG, GIF and WebP images can be edited$/,
      () => t('Only JPEG, PNG, GIF and WebP images can be edited.'),
    ],
    // copying and moving (relocate.js)
    [/^(.+) already exists$/, (m) => t('“{name}” already exists.', { name: m[1] })],
    [
      /^the address (.+) is already used by (.+)$/,
      (m) => t('The address {address} is already used by “{page}”.', { address: m[1], page: m[2] }),
    ],
    [/^(.+) is an existing folder$/, (m) => t('“{name}” is an existing folder.', { name: m[1] })],
    // a hidden part of a site the user does not see (see site.PartPeople.Hidden): its names are not free for them
    [/^the address (.+) is not free$/, (m) => t('The address {address} is not free.', { address: m[1] })],
    [/^(?:resource already exists: )?the name is not free: (.+)$/, (m) => t('“{name}” is not free.', { name: m[1] })],
    [/^(.+) is not free$/, (m) => t('“{name}” is not free.', { name: m[1] })],
    [
      /^(\d+) page\(s\) you do not see refer to this;/,
      (m) =>
        tn(
          Number(m[1]),
          '{n} page you do not see refers to this. Somebody who sees it can move it, or you move it without updating the references.',
          '{n} pages you do not see refer to this. Somebody who sees them can move it, or you move it without updating the references.',
        ),
    ],
    [
      /^(\d+) page\(s\) you do not see will still point at the old address$/,
      (m) =>
        tn(
          Number(m[1]),
          '{n} page you do not see will still point at the old address.',
          '{n} pages you do not see will still point at the old address.',
        ),
    ],
    [
      /^this holds parts you do not see/,
      () => t('This holds parts you do not see; only somebody who sees all of it may do it.'),
    ],
    [
      /^this request holds changes you do not see/,
      () => t('This request holds changes you do not see; somebody who sees all of it decides about it.'),
    ],
    [
      /^the definition of this site names parts of it you do not see/,
      () =>
        t('The definition of this site names parts of it you do not see; only somebody who sees all of it reads it.'),
    ],
    [
      /the person it is for does not see what it is about/,
      () => t('The person it is for does not see what it is about.'),
    ],
    [/^(.+) does not exist$/, (m) => t('“{name}” does not exist.', { name: m[1] })],
    [
      /^only pages, media and folders inside a site can be copied or moved$/,
      () => t('Only pages, media and folders inside a site can be copied or moved.'),
    ],
    [
      /^a move stays inside one site/,
      () => t('Moving only works inside one site. Copy it to the other site and delete the original.'),
    ],
    [/^the root of a site cannot be copied or moved$/, () => t('The root folder of a site cannot be copied or moved.')],
    [
      /^the metadata of a file or folder go with it and cannot be written, copied, moved or deleted on their own$/,
      () =>
        t('The metadata of a file or folder go with it and cannot be written, copied, moved or deleted on their own.'),
    ],
    [
      /^the target must not be the source or inside it$/,
      () => t('The target must not be the source itself or a place inside it.'),
    ],
    [
      /^the site settings and the navigation cannot be copied or moved$/,
      () => t('The settings and the navigation of a site cannot be copied or moved.'),
    ],
    [/^the home page cannot be moved or renamed/, () => t('The home page cannot be moved or renamed (copying works).')],
    [/^a page needs a name ending in \.yaml$/, () => t('The name of a page must end in .yaml.')],
    [/^a media file cannot become a page$/, () => t('A media file cannot become a page.')],
    [/^this file type is not allowed for media$/, () => t('This file type is not allowed for media.')],
    [/^names starting with a dot are reserved$/, () => t('Names starting with a dot are reserved.')],
    [/^the folder holds nothing that could be moved$/, () => t('The folder holds nothing that could be moved.')],
    [/^(.+) already exists as a file$/, (m) => t('“{name}” already exists as a file.', { name: m[1] })],
    [
      /^the folder holds more than (\d+) files/,
      (m) => t('The folder holds more than {n} files. Please move it in smaller parts.', { n: m[1] }),
    ],
    [
      /^(\d+) page\(s\) will still point at the old address and be broken until you fix them \(publishing is blocked while links are broken\): (.*)$/,
      (m) =>
        tn(
          Number(m[1]),
          '{n} page will still point at the old address and be broken until you fix it (publishing is blocked while links are broken): {pages}',
          '{n} pages will still point at the old address and be broken until you fix them (publishing is blocked while links are broken): {pages}',
          { pages: m[2] },
        ),
    ],
    [
      /^(\d+) pages? changes? into the shape of this version, as its changes say: (.*)$/,
      (m) =>
        tn(
          Number(m[1]),
          '{n} page changes into the shape of this version, as its changes say: {pages}',
          '{n} pages change into the shape of this version, as its changes say: {pages}',
          { pages: morePages(m[2]) },
        ),
    ],
    [
      /^(\d+) pages? would fail at publishing until changed: (.*)$/,
      (m) =>
        tn(
          Number(m[1]),
          '{n} page would fail at publishing until it is changed: {pages}',
          '{n} pages would fail at publishing until they are changed: {pages}',
          { pages: morePages(m[2]) },
        ),
    ],
    [
      /^references in the copy that point at nothing: (.*)$/,
      (m) => t('References in the copy that point at nothing: {refs}', { refs: m[1] }),
    ],
    [
      /^a redirect can only be left for a single page; none was created$/,
      () => t('A redirect can only be left for a single page; none was created.'),
    ],
    [
      /^the title of the copy could not be changed automatically/,
      () => t('The title of the copy could not be changed automatically; it keeps the title of the original.'),
    ],
    [
      /^(.+): the page contains text that looks like a path in a way that cannot be rewritten safely$/,
      (m) =>
        t(
          '“{page}” contains text that looks like a path and cannot be rewritten safely. Adjust the page by hand, or move without adjusting references.',
          { page: m[1] },
        ),
    ],
    [
      /^(.+): (the page would not be valid YAML|cannot parse the page).*$/,
      (m) => t('“{page}” cannot be rewritten safely.', { page: m[1] }),
    ],
    // sign-in, password and accounts
    [/^Request from a foreign origin refused\.$/, () => t('Request from a foreign origin refused.')],
    [/^The request is incomplete\.$/, () => t('The request is incomplete.')],
    [
      /^Too many attempts\. Please try again in (\d+) minutes?\.$/,
      (m) =>
        tn(
          Number(m[1]),
          'Too many attempts. Please try again in {n} minute.',
          'Too many attempts. Please try again in {n} minutes.',
        ),
    ],
    [/^Please sign in first\.$/, () => t('Please sign in first.')],
    [/^The current password is wrong\.$/, () => t('The current password is wrong.')],
    [/^The code is wrong\.$/, () => t('The code is wrong.')],
    [
      /^Setting up the app took too long\. Please start again\.$/,
      () => t('Setting up the app took too long. Please start again.'),
    ],
    [/^Second factors are switched off here\.$/, () => t('Second factors are switched off here.')],
    [
      /^Your account needs a second factor\. You can set up another one, but not go without one\.$/,
      () => t('Your account needs a second factor. You can set up another one, but not go without one.'),
    ],
    [/^The passkey was not accepted\.$/, () => t('The passkey was not accepted.')],
    [
      /^Adding the passkey took too long\. Please start again\.$/,
      () => t('Adding the passkey took too long. Please start again.'),
    ],
    [
      /^This passkey is synced to other devices\. Your account needs one that stays on its device\.$/,
      () => t('This passkey is synced to other devices. Your account needs one that stays on its device.'),
    ],
    [/^This passkey is added already\.$/, () => t('This passkey is added already.')],
    [/^An account has at most 20 passkeys\.$/, () => t('An account has at most 20 passkeys.')],
    [/^There is no such passkey\.$/, () => t('There is no such passkey.')],
    [/^the name of a passkey has at most 64 characters$/, () => t('The name of a passkey has at most 64 characters.')],
    [/^This session has ended already\.$/, () => t('This session has ended already.')],
    [
      /^You are working in this session: sign out to end it\.$/,
      () => t('You are working in this session: sign out to end it.'),
    ],
    [
      /^The sessions cannot be ended right now\. Please try again later\.$/,
      () => t('The sessions cannot be ended right now. Please try again later.'),
    ],
    [/^There is no such token\.$/, () => t('There is no such token.')],
    [/^API tokens are switched off\.$/, () => t('API tokens are switched off.')],
    [
      /^Please sign out and in again first, then make the token\.$/,
      () => t('Please sign out and in again first, then make the token.'),
    ],
    [
      /^The token cannot be made right now\. Please try again later\.$/,
      () => t('The token cannot be made right now. Please try again later.'),
    ],
    [
      /^The token cannot be revoked right now\. Please try again later\.$/,
      () => t('The token cannot be revoked right now. Please try again later.'),
    ],
    [
      /^An account has at most 20 API tokens\. Please revoke one first\.$/,
      () => t('An account has at most 20 API tokens. Please revoke one first.'),
    ],
    [/^A token has only roles your account has\.$/, () => t('A token has only roles your account has.')],
    [
      /^The policy of the sign-in does not allow your tokens one of these roles\.$/,
      () => t('The policy of the sign-in does not allow your tokens one of these roles.'),
    ],
    [/^the name of a token has 1 to 64 characters$/, () => t('The name of a token has 1 to 64 characters.')],
    [/^a token needs at least one role$/, () => t('A token needs at least one role.')],
    [/^there is no site "(.*)"$/, (m) => t('There is no site “{name}”.', { name: m[1] })],
    [/^"(.*)" names no site$/, (m) => t('“{name}” names no site.', { name: m[1] })],
    [
      /^a token limited to sites has no role admin, which works on all of them$/,
      () => t('A token limited to sites has no role admin, which works on all of them.'),
    ],
    [
      /^a token lasts at least a day and at most (\d+) days$/,
      (m) => t('A token lasts at least a day and at most {n} days.', { n: m[1] }),
    ],
    [/^an account has at most 20 API tokens$/, () => t('An account has at most 20 API tokens.')],
    [/^the account has no second factor$/, () => t('The account has no second factor.')],
    [/^The password needs at least 10 characters\.$/, () => t('The password needs at least 10 characters.')],
    [/^The password is too long \(at most 256 bytes\)\.$/, () => t('The password is too long (at most 256 bytes).')],
    [
      /^The password must not be the same as the username\.$/,
      () => t('The password must not be the same as the username.'),
    ],
    [
      /^The password is too common\. Please choose something of your own\.$/,
      () => t('The password is too common. Please choose something of your own.'),
    ],
    [/^A single repeated character is too simple\.$/, () => t('A single repeated character is too simple.')],
    [/^The new password must differ from the old one\.$/, () => t('The new password must differ from the old one.')],
    [/^The password contains invalid characters\.$/, () => t('The password contains invalid characters.')],
    [/^The password does not meet the rules\.$/, () => t('The password does not meet the rules.')],
    [/^You have to change your password first\.$/, () => t('You have to change your password first.')],
    [/^the built-in user management is not active$/, () => t('The built-in user management is not active.')],
    [/^This account does not exist\.$/, () => t('This account does not exist.')],
    [/^This username is already taken\.$/, () => t('This username is already taken.')],
    [/^At least one active administrator must remain\.$/, () => t('At least one active administrator must remain.')],
    [
      /^You cannot do that to your own account/,
      () =>
        t(
          'You cannot do that to your own account (lock it, delete it or give up the administrator role). Please ask another administrator to do it.',
        ),
    ],
    [
      /^username must be 3 to 40 characters/,
      () => t('The username must have 3 to 40 characters (a-z, 0-9, . _ -) and start with a letter or digit.'),
    ],
    [/^display name is too long/, () => t('The display name is too long (at most 80 characters).')],
    [/^invalid or repeated role (.+)$/, (m) => t('Invalid or repeated role “{role}”.', { role: quoted(m[1]) })],
    [
      /^invalid or repeated way of signing in (.+)$/,
      (m) => t('Invalid or repeated way of signing in “{provider}”.', { provider: quoted(m[1]) }),
    ],
    [/^the e-mail address is not valid$/, () => t('The e-mail address is not valid.')],
    [
      /^an account that signs in through a provider needs an e-mail address$/,
      () => t('An account that signs in through a provider needs an e-mail address.'),
    ],
    [
      /^Another account has this e-mail address already\.$/,
      () => t('Another account has this e-mail address already.'),
    ],
    [/^There is no such way of signing in\.$/, () => t('There is no such way of signing in.')],
    // the groups (auth/groups.go)
    [/^This group does not exist\.$/, () => t('This group does not exist.')],
    [/^There is a group of this name already\.$/, () => t('There is a group of this name already.')],
    [
      /^the name of a group must be 1 to 32 characters/,
      () => t('The name of a group must have 1 to 32 characters (a-z, 0-9, _ -) and start with a letter.'),
    ],
    [/^the title of a group is too long/, () => t('The title of a group is too long (at most 80 characters).')],
    [
      /^the description of a group is too long/,
      () => t('The description of a group is too long (at most 500 characters).'),
    ],
    [/^invalid or repeated group (\S+)$/, (m) => t('Invalid or repeated group “{group}”.', { group: quoted(m[1]) })],
    [/^there is no account (.+)$/, (m) => t('There is no account “{name}”.', { name: quoted(m[1]) })],
    [/^there is no group (.+)$/, (m) => t('There is no group “{group}”.', { group: quoted(m[1]) })],
    [/^That did not work\.$/, () => t('That did not work.')],
    // extensions
    [
      /^the extensions cannot be used together: (.*)$/,
      (m) => t('The extensions cannot be used together: {problems}', { problems: m[1] }),
    ],
    [/^extension (\S+) not found$/, (m) => t('The extension “{name}” is not installed.', { name: m[1] })],
    // the types made in the editorial UI (types_api.go)
    [/^invalid extension name/, () => t('The name of an extension has small letters, digits, - and _ only.')],
    [/^an extension needs a title$/, () => t('An extension needs a title.')],
    [/there is an extension (\S+) already$/, (m) => t('There is an extension “{name}” already.', { name: m[1] })],
    [
      /^the extension (\S+) is not one made in the editorial UI/,
      (m) => t('The types of the extension “{name}” are changed in its files.', { name: m[1] }),
    ],
    [/^the types cannot be saved: /, () => t('The types cannot be saved like this:')],
    [
      /^the types would give the sites that use the extension problems: /,
      () => t('The types would give the sites that use the extension problems:'),
    ],
    [
      /^pages have the types that would be removed: (.*)$/,
      (m) => t('Pages have the types that would be removed: {types}', { types: m[1] }),
    ],
    // language packs (languages_api.go)
    [/^invalid language code \(like fr or pt-BR\)$/, () => t('That is no language code (like fr or pt-BR).')],
    [/^no language (\S+) is installed$/, (m) => t('No language pack for “{code}” is installed.', { code: m[1] })],
    // translating Camus text by text (languagetexts_api.go, langpack/translate.go)
    [/^you may not translate this language$/, () => t('You may not translate this language.')],
    [/^English is the language the texts of Camus are written in\.$/, () => t('English is the source of the texts.')],
    [/^Somebody else changed this text meanwhile\.$/, () => t('Somebody else changed this text meanwhile.')],
    [/^The language has no pack yet: /, () => t('The language has no pack yet: give it its name first.')],
    [/^The formats are not complete: /, () => t('The formats are not complete: Camus would leave them out.')],
    [/: "(.*)" is no text of Camus$/, () => t('This is no text of Camus.')],
    [
      /^the translation(?: \(([^)]+)\))? has the placeholders \[(.*)\], the text \[(.*)\]$/,
      (m) =>
        t('The placeholders have to stay as in the text: {want}; the translation has {got}.', {
          want: m[3] || t('none'),
          got: m[2] || t('none'),
        }),
    ],
    [/^the forms need one for "other"$/, () => t('The form “other” is needed: it stands for every other number.')],
    [/^"([^"]*)" is no form /, (m) => t('“{form}” is no plural form.', { form: m[1] })],
    // the workspaces (workspaces_api.go, package workspace)
    [
      /^this lies outside the paths of the workspace/,
      () => t('This lies outside the paths of the workspace: it can be read here, not changed.'),
    ],
    [
      /^a workspace holds this exclusively: .*? \((.+)\): (\S+)$/,
      (m) =>
        t('The workspace “{workspace}” holds {path}: it is changed there until the workspace is deleted.', {
          workspace: m[1],
          path: m[2],
        }),
    ],
    [/^you are no member of this workspace$/, () => t('You are no member of this workspace.')],
    [/^workspace not found: (.+)$/, (m) => t('The workspace “{name}” does not exist.', { name: m[1] })],
    [
      /^a workspace of that name exists already: (.+)$/,
      (m) => t('A workspace named “{name}” exists already.', { name: m[1] }),
    ],
    [
      /^invalid workspace: the name "(.*)" is not small letters/,
      (m) => t('“{name}” is no name for a workspace: use small letters, digits and -.', { name: m[1] }),
    ],
    [/^invalid workspace: there is no site "(.*)"$/, (m) => t('There is no site “{name}”.', { name: m[1] })],
    [/^invalid workspace: the path "(.*)"$/, (m) => t('“{path}” is no path of the site.', { path: m[1] })],
    [
      /^invalid workspace: a workspace needs at least one path/,
      () => t('A workspace needs at least one folder or page of the site.'),
    ],
    [
      /^invalid workspace: the workspace has changes in the site "(.*)"/,
      (m) => t('The workspace has changes in the site “{site}”: publish or discard them first.', { site: m[1] }),
    ],
    [
      /^(\d+) change\(s\) of the workspace went live in another state since/,
      (m) =>
        tn(
          Number(m[1]),
          'A change of the workspace went live in another state since: keep it or give it up first (under “Workspaces”).',
          '{n} changes of the workspace went live in another state since: keep or give them up first (under “Workspaces”).',
        ),
    ],
    [
      /^workspaces work on this site; /,
      () =>
        t('Workspaces work on this site: publish or discard their changes and delete them first (under “Workspaces”).'),
    ],
    [/^this server has no workspaces$/, () => t('This server keeps no workspaces.')],
    [
      /^the conflict changed since it was looked at/,
      () => t('The conflict changed since you looked at it: look at it again.'),
    ],
    [/^the change is in no conflict/, () => t('The change is in no conflict (any more).')],
    [
      /^only a page or metadata that both versions have can be merged/,
      () => t('Only a page or metadata that both versions have can be merged field by field.'),
    ],
    [
      /^choose a version for every field, and every passage of a text, that both changed$/,
      () => t('Choose a version for every field and every passage both changed.'),
    ],
    [
      /^the page was not saved since your draft began/,
      () => t('The page was not saved since your draft began: save your draft.'),
    ],
    [
      /^your draft or the page changed since the merge was proposed/,
      () => t('Your draft or the page changed since the merge was proposed: merge again.'),
    ],
    [
      /^(\d+) file\(s\) changed in the working tree since the workspace changed them/,
      (m) =>
        tn(
          Number(m[1]),
          'A file changed in the working tree since the workspace changed it: overwrite it or leave it out.',
          '{n} files changed in the working tree since the workspace changed them: overwrite them or leave them out.',
        ),
    ],
    // a site that requires accessibility (publish/accessibility.go)
    [
      /^publish rejected: (\d+) page\(s\) with barriers for people with disabilities/,
      (m) =>
        tn(
          Number(m[1]),
          'Publishing is refused: a page has errors that keep people with disabilities out.',
          'Publishing is refused: {n} pages have errors that keep people with disabilities out.',
        ),
    ],
    // a check of a plugin holds it (publish/pluginchecks.go)
    [
      /^publish rejected by the checks of the plugins: (\d+) finding/,
      (m) =>
        tn(
          Number(m[1]),
          'Publishing is refused: a check of a plugin holds it.',
          'Publishing is refused: {n} findings of the checks of the plugins hold it.',
        ),
    ],
    // the site store (sites_api.go, package site); the list of the sites gives the problems without "site <name>: " in
    // front
    [/^publish rejected: (site .*)$/, (m) => t('Publishing is refused: {problem}', { problem: message(m[1]) })],
    [
      /^(?:site \S+: )?the host (\S+) belongs to the site (\S+) already$/,
      (m) => t('The address {host} belongs to the site “{site}” already.', { host: m[1], site: m[2] }),
    ],
    [
      /^(?:site \S+: )?the host (\S+) belongs to the language (\S+) of the site (\S+) already$/,
      (m) =>
        t('The address {host} belongs to the language {lang} of the site “{site}” already.', {
          host: m[1],
          lang: m[2],
          site: m[3],
        }),
    ],
    // the fallbacks of the languages (see site/fallbacks.go)
    [
      /^(?:site \S+: )?fallbacks needs a further language/,
      () => t('Only a site with several languages has fallbacks.'),
    ],
    [
      /^(?:site \S+: )?fallbacks: "(.*)" is no language of the site/,
      (m) => t('{lang} is no language of the site: only its languages have fallbacks.', { lang: m[1] }),
    ],
    [
      /^(?:site \S+: )?fallbacks\.(\S+): "(.*)" is no language of the site/,
      (m) => t('{other} is no language of the site and cannot stand in for {lang}.', { lang: m[1], other: m[2] }),
    ],
    [
      /^(?:site \S+: )?fallbacks\.(\S+): a language does not fall back to itself/,
      (m) => t('{lang} cannot stand in for itself.', { lang: m[1] }),
    ],
    [
      /^(?:site \S+: )?fallbacks\.(\S+): (\S+) is named twice/,
      (m) => t('{lang} names {other} twice as a fallback.', { lang: m[1], other: m[2] }),
    ],
    // the addresses of the languages with hosts of their own (see site/languagehosts.go)
    [
      /^(?:site \S+: )?language_hosts needs the public address of the site/,
      () => t('A language with hosts of its own needs the public address of the site: its pages link to it.'),
    ],
    [
      /^(?:site \S+: )?language_hosts: "(.*)" is no further language of the site/,
      (m) =>
        t('{lang} is no further language of the site: only those after the first have hosts of their own.', {
          lang: m[1],
        }),
    ],
    [
      /^(?:site \S+: )?language_hosts\.(\S+): invalid host "(.*)" \(/,
      (m) =>
        t('“{host}” is no address for {lang}. Use names such as example.com, each once, without a port.', {
          host: m[2],
          lang: m[1],
        }),
    ],
    [
      /^(?:site \S+: )?language_hosts\.(\S+): no host$/,
      (m) => t('{lang} has a public address, but no hosts.', { lang: m[1] }),
    ],
    [
      /^(?:site \S+: )?language_hosts\.(\S+): invalid base_url "(.*)" \(/,
      (m) =>
        t('“{address}” is no public address for {lang}. Use one such as https://example.com.', {
          address: m[2],
          lang: m[1],
        }),
    ],
    [
      /^(?:site \S+: )?the host of language_hosts\.(\S+)\.base_url (\S+) is not one of its hosts: add (\S+) to them$/,
      (m) =>
        t('The public address {address} of {lang} is none of its hosts: add {host} to them.', {
          address: m[2],
          lang: m[1],
          host: m[3],
        }),
    ],
    [
      /^(?:site \S+: )?only one default site is possible, and it is (\S+)$/,
      (m) => t('Only one site can be the default site, and it is “{site}”.', { site: m[1] }),
    ],
    [
      /^(?:site \S+: )?invalid host "(.*)" \(/,
      (m) =>
        t(
          '“{host}” is not an address a site can have: a name such as shop.example.org, *.example.org for all its subdomains, or an IP address, without a port.',
          { host: m[1] },
        ),
    ],
    [
      /^(?:site \S+: )?invalid language "(.*)" \(/,
      (m) => t('“{lang}” is no language code. Use one such as de, en or pt-BR.', { lang: m[1] }),
    ],
    [
      /^(?:site \S+: )?the language (\S+) is named twice$/,
      (m) => t('The language {lang} is named twice.', { lang: m[1] }),
    ],
    [
      /^(?:site \S+: )?expect_translations needs a further language/,
      () => t('Translations can be expected only of a site with a further language.'),
    ],
    [
      /^(?:site \S+: )?invalid folder "(.*)" in expect_translations/,
      (m) => t('“{folder}” is no folder of the site. Name one such as / or /events.', { folder: m[1] }),
    ],
    [
      /^(?:site \S+: )?(\S+) in expect_translations lies in the folder of a further language/,
      (m) =>
        t('{folder} lies in the folder of a further language: name the folder of the default language.', {
          folder: m[1],
        }),
    ],
    [
      /^(?:site \S+: )?the folder (\S+) is named twice in expect_translations$/,
      (m) => t('The folder {folder} is named twice.', { folder: m[1] }),
    ],
    // making a translation (translations_api.go)
    [
      /^(\S+) is the translation into (\S+) already$/,
      (m) => t('{page} is the translation into {lang} already.', { page: m[1], lang: m[2] }),
    ],
    [/^(\S+) is the original, in (\S+)$/, (m) => t('{page} is the original, in {lang}.', { page: m[1], lang: m[2] })],
    [
      /^(\S+) is not in the folder of (\S+) \((\S+)\)$/,
      (m) => t('{path} is not in the folder of {lang} ({folder}).', { path: m[1], lang: m[2], folder: m[3] }),
    ],
    [
      /^(\S+) must lie as deep in the folder of (\S+) as the original (\S+) lies in its own$/,
      (m) =>
        t('{path} must lie as deep in the folder of {lang} as the original {original} lies in its own.', {
          path: m[1],
          lang: m[2],
          original: m[3],
        }),
    ],
    [
      /^"(.*)" is not a valid name: use letters, digits, - and _$/,
      (m) => t('“{name}” is not a valid name: use letters, digits, - and _.', { name: m[1] }),
    ],
    [
      /^(\S+) is translated into (\S+) as (\S+) already$/,
      (m) => t('{folder} is translated into {lang} as {version} already.', { folder: m[1], lang: m[2], version: m[3] }),
    ],
    [
      /^(\S+) translates (\S+) already$/,
      (m) => t('{folder} translates {other} already.', { folder: m[1], other: m[2] }),
    ],
    [/^(\S+) exists already$/, (m) => t('{path} exists already.', { path: m[1] })],
    // the links between the language versions of the pages (package translation)
    [
      /^translation_of must be a reference to a page or folder, like ref:\/about \(not "(.*)"\)$/,
      (m) =>
        t('The original must be a reference to a page or folder, like ref:/about (not “{value}”).', { value: m[1] }),
    ],
    [
      /^translation_of names (\S+), a page in its own language \((\S+)\)$/,
      (m) => t('Its original {page} is in its own language ({lang}).', { page: m[1], lang: m[2] }),
    ],
    [
      /^translation_of (\S+) is itself a translation: name its original (\S+)$/,
      (m) => t('Its original {page} is itself a translation: name {original} instead.', { page: m[1], original: m[2] }),
    ],
    [
      /^(\S+) already translates (\S+) into (\S+)$/,
      (m) => t('{other} translates {page} into {lang} already.', { other: m[1], page: m[2], lang: m[3] }),
    ],
    [
      /^(?:site \S+: )?invalid timezone "(.*)" \(/,
      (m) => t('“{zone}” is not a time zone. Use a name such as Europe/Berlin.', { zone: m[1] }),
    ],
    [
      /^(?:site \S+: )?invalid base_url "(.*)" \(/,
      (m) => t('“{address}” is not a public address. Use one such as https://example.org.', { address: m[1] }),
    ],
    [
      /^(?:site \S+: )?the host of base_url (\S+) is not one of its hosts: add (\S+) to them$/,
      (m) =>
        t('The public address {address} leads to another site: add {host} to the addresses of this one.', {
          address: m[1],
          host: m[2],
        }),
    ],
    [
      /^(?:site \S+: )?registration needs the public address of the site/,
      () => t('Visitors can register only with a public address: their e-mail links to it.'),
    ],
    [
      /^(?:site \S+: )?registration_notify needs registration/,
      () => t('Whom to tell of a registration only counts where visitors register.'),
    ],
    [
      /^(?:site \S+: )?invalid address "(.*)" in registration_notify/,
      (m) => t('“{email}” is no e-mail address.', { email: m[1] }),
    ],
    [/^(?:site \S+: )?a goal needs a name$/, () => t('Every goal needs a name.')],
    [
      /^(?:site \S+: )?the name of the goal "(.*)" is longer than (\d+) letters$/,
      (m) => t('The name of the goal “{goal}” is longer than {n} letters.', { goal: m[1], n: m[2] }),
    ],
    [/^(?:site \S+: )?the goal "(.*)" is named twice$/, (m) => t('Two goals are called “{goal}”.', { goal: m[1] })],
    [
      /^(?:site \S+: )?the goal "(.*)" needs either a page or an event$/,
      (m) => t('The goal “{goal}” needs the page that reaches it.', { goal: m[1] }),
    ],
    [
      /^(?:site \S+: )?invalid path "(.*)" of the goal "(.*)" \(/,
      (m) =>
        t('“{path}” of the goal “{goal}” is no path of the site: it begins with /, as /tickets/thanks or /events/*.', {
          path: m[1],
          goal: m[2],
        }),
    ],
    [/^(?:site \S+: )?a site has at most (\d+) goals$/, (m) => t('A site has at most {n} goals.', { n: m[1] })],
    [
      /^only who publishes the site sets its goals and its script$/,
      () => t('Only who publishes the site sets its goals and its script.'),
    ],
    [
      /^(?:site \S+: )?analytics_consent\.(\S+): invalid privacy page "(.*)" \(/,
      (m) =>
        t('“{page}” ({language}) is no page of the site: it begins with /, as /privacy or /privacy#statistics.', {
          page: m[2],
          language: i18n.languageName(m[1]),
        }),
    ],
    [
      /^(?:site \S+: )?analytics_consent\.(\S+): the question is longer than (\d+) characters$/,
      (m) =>
        t('The question in {language} is longer than {n} characters.', { language: i18n.languageName(m[1]), n: m[2] }),
    ],
    [
      /^(?:site \S+: )?invalid root "(.*)" \(/,
      (m) => t('“{folder}” is not a folder a site can have: it has to lie under /sites.', { folder: m[1] }),
    ],
    [
      /^(?:site \S+: )?the root (\S+) is the one of the site (\S+)$/,
      (m) => t('The folder {folder} belongs to the site “{site}” already.', { folder: m[1], site: m[2] }),
    ],
    [
      /^(?:site \S+: )?the name "(.*)" is reserved for the library$/,
      (m) => t('“{name}” is the name of the library; a site cannot have it.', { name: m[1] }),
    ],
    [
      /^(?:site \S+: )?invalid name "(.*)" \(/,
      (m) =>
        t(
          '“{name}” is not a name a site can have: lower-case letters, digits, - and _, starting with a letter or a digit.',
          { name: m[1] },
        ),
    ],
    [
      /^(?:site \S+: )?\/site-store\/(\S+)\.yml is not read/,
      (m) => t('The file of “{site}” ends in .yml and is not read; the file of a site ends in .yaml.', { site: m[1] }),
    ],
    [
      /^(?:site \S+: )?\/site-store\/(\S+)\.yaml: ([^\n]*)/,
      (m) => t('The file of “{site}” cannot be read: {error}', { site: m[1], error: m[2] }),
    ],
    [/^the site (\S+) exists already$/, (m) => t('The site “{site}” exists already.', { site: m[1] })],
    [/^the site has this name already$/, () => t('The site has this name already.')],
    [
      /^the site was changed by someone else in the meantime$/,
      () => t('Somebody else changed the site in the meantime. Close the dialog and try again.'),
    ],
    [
      /^the folder (\S+) exists already; move it away or choose another name$/,
      (m) => t('The folder {folder} exists already. Move it away or choose another name.', { folder: m[1] }),
    ],
    [
      /^the folder (\S+) holds the site (\S+) \((\S+)\)$/,
      (m) => t('The folder {folder} holds the site “{site}” ({root}).', { folder: m[1], site: m[2], root: m[3] }),
    ],
    [
      /^(\S+): a git repository inside the folder is not deleted from here$/,
      (m) => t('{path}: a git repository inside the folder is not deleted from here.', { path: m[1] }),
    ],
    [
      /^the definition of (\S+) cannot be read/,
      (m) => t('The file of “{site}” cannot be read. Correct it first.', { site: m[1] }),
    ],
    // the trash (trash_api.go)
    [
      /: it cannot be kept in the trash, so it is not deleted$/,
      () => t('It cannot be put into the trash right now, so it was not deleted.'),
    ],
    [
      /^only whoever deleted it, or an administrator, removes it for good$/,
      () => t('Only whoever deleted it, or an administrator, removes it for good.'),
    ],
    // the AI assistance (ai_api.go, package ai)
    [/^the AI service failed: (.*)$/s, (m) => t('The AI service failed: {error}', { error: m[1] })],
    [
      /^you have used up today's requests to the AI service$/,
      () => t('You have used up today’s requests to the AI service.'),
    ],
    [/^the AI service cannot look at images$/, () => t('The AI service cannot look at images.')],
    [/^the site does not use the AI service for this$/, () => t('This site does not use the AI service for this.')],
    [/^the page is no translation of another page$/, () => t('This page is no translation of another page.')],
    [/^the page has another type than its original$/, () => t('This page has another type than its original.')],
    [
      /^which texts of the original changed is not known; translate all of them$/,
      () => t('Which texts of the original changed is not known.'),
    ],
    [
      /^the page was changed while it was being translated$/,
      () => t('The page was changed while it was being translated. Try again.'),
    ],
    [/^there is no text to work on$/, () => t('There is no text to work on.')],
    [/^the help assistant is not switched on$/, () => t('The help assistant is not switched on.')],
    [
      /^questions about running Camus are for administrators$/,
      () => t('Questions about running Camus are for administrators.'),
    ],
    // publishing
    [
      /being prepared takes it live already/i,
      () => t('A release that is being prepared takes this live already. There is nothing to publish.'),
    ],
    [/nothing to publish/i, () => t('The selection does not differ from the live state. There is nothing to publish.')],
    [/needs an active release/i, () => t('No release is live yet. Publish everything first.')],
    [/active release changed/i, () => t('Meanwhile another release went live. Please try again.')],
    [/unknown site/i, () => t('This site is not known.')],
    [
      /neither in the working tree nor in the active release/i,
      () => t('This path exists neither in the working tree nor live.'),
    ],
    // the four-eyes approval
    [/^publishing needs an approval/, () => t('Publishing needs an approval. Submit the changes for approval.')],
    [
      /^a release that was never live goes live only through an approval$/,
      () => t('A release that was never live goes live only through an approval.'),
    ],
    [
      /^your roles do not allow publishing in an emergency$/,
      () => t('Your roles do not allow publishing in an emergency.'),
    ],
    [/^only whoever submitted a request withdraws it$/, () => t('Only whoever submitted a request can withdraw it.')],
    [/^say why the request is rejected$/, () => t('Say why you reject the request.')],
    [
      /^nobody approves what they submitted or published themselves$/,
      () => t('Nobody approves what they submitted or published themselves.'),
    ],
    [/^nobody approves changes they wrote themselves$/, () => t('Nobody approves changes they wrote themselves.')],
    [
      /^the log of the approvals was changed past Camus/,
      () => t('The log of the approvals was changed past Camus. Nothing is decided until it is put back.'),
    ],
    [/^approval request not found$/, () => t('This request does not exist.')],
    [
      /^none of the approvals this request needs is yours to give$/,
      () => t('None of the approvals this request needs is yours to give.'),
    ],
    [
      /^you approved this request already; it waits for further approvals$/,
      () => t('You approved this request already; it waits for further approvals.'),
    ],
    [
      /^what you approve for has its approvals already; the request waits for others$/,
      () => t('What you approve for has its approvals already; the request waits for others.'),
    ],
    [
      /^only a reviewer of the workspace decides about its changes$/,
      () => t('Only a reviewer of the workspace decides about its changes.'),
    ],
    [/^you need the role publisher for this$/, () => t('You need the role “publisher” for this.')],
    [/^only a manager of the workspace does this$/, () => t('Only a manager of the workspace does this.')],
    [
      /^somebody else wrote some of these changes too: a manager of the workspace discards them$/,
      () => t('Somebody else wrote some of these changes too: a manager of the workspace discards them.'),
    ],
    [
      /^you wrote some of these changes: another reviewer of the workspace takes them/,
      () => t('You wrote some of these changes: another reviewer of the workspace takes them into the working tree.'),
    ],
    [/^these changes wait for an approval already/, () => t('These changes wait for approval already.')],
    [
      /^these changes wait for an approval in a request somebody else submitted/,
      () => t('These changes wait for approval in a request somebody else submitted. It has to be decided first.'),
    ],
    [/^the request has been decided already$/, () => t('The request has been decided already.')],
    // changes with a time (publish/schedule.go)
    [/^a time is needed to schedule a release$/, () => t('Choose when it goes live.')],
    [/^the time lies in the past$/, () => t('The time lies in the past.')],
    [/^invalid time: /, () => t('The time cannot be read.')],
    [/^the request does not wait for its time$/, () => t('The request does not wait for its time.')],
    [/^the request is being made live already$/, () => t('The request is being made live already.')],
    [
      /^what was chosen is to go live at a later time, in: /,
      () =>
        t(
          'What you chose is to go live at a later time, in a request under “Approvals”. There its time can be changed, or it can go live now; to submit its changes anew, withdraw it first.',
        ),
    ],
    [
      /^the time of an approved request is changed by somebody who may approve it/,
      () =>
        t(
          'The time of an approved request is changed by somebody who may approve it, that of another one by whoever submitted it.',
        ),
    ],
    [/^an emergency goes live at once; it has no time$/, () => t('An emergency goes live at once; it has no time.')],
    [
      /^the request is no emergency waiting to be confirmed$/,
      () => t('The request is no emergency waiting to be confirmed.'),
    ],
    [
      /^another release went live in the meantime with changes to the same paths/,
      () => t('Meanwhile another release with changes to the same paths went live. Submit the changes again.'),
    ],
    [
      /^(\d+) changed file\(s\) were changed outside of Camus, and nobody can tell who wrote them: (.*)$/,
      (m) =>
        tn(
          Number(m[1]),
          '{n} changed file was changed outside of Camus; nobody can tell who wrote it: {paths}',
          '{n} changed files were changed outside of Camus; nobody can tell who wrote them: {paths}',
          { paths: m[2] },
        ),
    ],
    // the tasks (tasks_api.go, package task)
    [/^invalid task: a task needs a title$/, () => t('A task needs a title.')],
    [
      /^invalid task: the title is longer than (\d+) characters$/,
      (m) => t('The title is longer than {n} characters.', { n: m[1] }),
    ],
    [
      /^invalid task: the (?:text|comment) is longer than (\d+) characters$/,
      (m) => t('The text is longer than {n} characters.', { n: m[1] }),
    ],
    [/^invalid task: the due date is a day/, () => t('The due date is no day.')],
    [/^invalid task: (\S+) does not exist$/, (m) => t('“{name}” does not exist.', { name: m[1] })],
    [
      /^invalid task: a task is for a person or for a role, not both$/,
      () => t('A task is for a person or for a role, not both.'),
    ],
    [/^invalid task: the comment is empty$/, () => t('The comment is empty.')],
    [/^task not found$/, () => t('This task does not exist (any more).')],
    [/^comment not found: /, () => t('This comment does not exist (any more).')],
    [
      /^the comment is somebody else's: only who wrote a comment may change it$/,
      () => t('Only who wrote a comment may change it.'),
    ],
    [
      /^the comment is somebody else's: only who wrote a comment, or an administrator, may delete it$/,
      () => t('Only who wrote a comment, or an administrator, may delete it.'),
    ],
    [
      /^there is no such hint \(any more\)/,
      () => t('There is nothing to do about this any more: it was fixed meanwhile.'),
    ],
    [/^invalid task: no hint is called /, () => t('Camus knows no such hint.')],
    [/^task not found: the hint is not dismissed$/, () => t('This hint is not set aside.')],
    [
      /^only who created a task, or an administrator, may delete it$/,
      () => t('Only who created a task, or an administrator, may delete it.'),
    ],
    // who may see a page, a file or a folder (access_api.go, package access); the words are those of access.js
    [
      /^only a publisher may change who may see a page, a file or a folder$/,
      () => t('Only a publisher changes who may see a page, a file or a folder.'),
    ],
    [
      /^only a publisher may make (\S+) visible to (.+) \(now: (.+)\)$/,
      (m) =>
        t('Only a publisher may make {path} visible to {who} (now: {before}).', {
          path: m[1],
          who: C.access.spoken(m[2]),
          before: C.access.spoken(m[3]),
        }),
    ],
    [
      /^(\S+) will be visible to (.+) \(now: (.+)\)$/,
      (m) =>
        t('{path} will be visible to {who} (now: {before}).', {
          path: m[1],
          who: C.access.spoken(m[2]),
          before: C.access.spoken(m[3]),
        }),
    ],
    [
      /^(?:invalid access setting: )?access must be a list/,
      () => t('Who may see it must be a list, like [authenticated].'),
    ],
    [/^(?:invalid access setting: )?access: write public instead of \*$/, () => t('Write public instead of *.')],
    [
      /^(?:invalid access setting: )?access: (.+) is not the name of a role$/,
      (m) => t('“{name}” is not the name of a role.', { name: m[1] }),
    ],
    [
      /^(?:invalid access setting: )?access: public and authenticated stand alone/,
      () => t('“public” and “authenticated” stand alone, without roles.'),
    ],
    // the visitors of a site (visitors_api.go, package visitor)
    [/^There is no such visitor\.$/, () => t('There is no such visitor.')],
    [
      /^The site has a visitor with this e-mail address already\.$/,
      () => t('The site has a visitor with this e-mail address already.'),
    ],
    [
      /^Visitors cannot have the roles of the editorial server/,
      () => t('Visitors cannot have the roles of the editorial server (editor, publisher, auditor, admin).'),
    ],
    [
      /^The site has no public address \(base_url in its definition\)/,
      () =>
        t('The site has no public address yet (base_url in its definition), which the link of an invitation needs.'),
    ],
    [/^The e-mail could not be sent\./, () => t('The e-mail could not be sent. Please try again later.')],
    [/^invalid account: "(.*)" is no e-mail address$/, (m) => t('“{email}” is no e-mail address.', { email: m[1] })],
    [/^invalid account: role "(.*)"$/, (m) => t('“{name}” is not the name of a role.', { name: m[1] })],
    [
      /^invalid account: the invitation was taken up$/,
      () => t('The visitor has chosen a password already: the invitation was taken up.'),
    ],
    [/^The visitor does not wait for approval/, () => t('The visitor does not wait for approval (any more).')],
    [/^The visitor does not sign in that way/, () => t('The visitor does not sign in that way (any more).')],
    [
      /^The address has not subscribed to this overview\.$/,
      () => t('The address has not subscribed to this overview (any more).'),
    ],
    [/^The entry is not there \(any more\)\.$/, () => t('The entry is not there (any more).')],
    [
      /^The overview offers no e-mail subscription on the live site/,
      () => t('The overview offers no e-mail subscription on the live site: publish it with its field on first.'),
    ],
    [
      /^The overview shows no entries on the live site yet\.$/,
      () => t('The overview shows no entries on the live site yet.'),
    ],
    [
      /^Your account has no e-mail address to send the test to\.$/,
      () => t('Your account has no e-mail address to send the test to.'),
    ],
    [
      /^The page is no entry of a newsletter/,
      () =>
        t(
          'The page is no entry of a newsletter: an article in the folder of an article overview that sends its articles whole.',
        ),
    ],
    // the plugins (plugins_api.go, package plugins)
    [/^the plugin answered \d+: (.+)$/s, (m) => t('The plugin did not do it: {error}', { error: m[1] })],
    [/^the plugin answered (\d+) /, (m) => t('The plugin answered with error {status}.', { status: m[1] })],
    [
      /^the site (.+) does not use the plugin (.+)$/,
      (m) => t('The site “{site}” does not use the plugin {plugin}.', { site: m[1], plugin: m[2] }),
    ],
    [
      /^the plugin (.+) has no action (.+)$/,
      (m) => t('The plugin {plugin} has no action “{action}”.', { plugin: m[1], action: m[2] }),
    ],
    [
      /^the plugin (.+) has no failed event /,
      (m) => t('The plugin {plugin} has no such failed event (any more).', { plugin: m[1] }),
    ],
    [
      /^the plugin (.+) does not ask for the right /,
      (m) => t('The plugin {plugin} does not ask for that right (any more).', { plugin: m[1] }),
    ],
    [
      /^the configuration of the server grants that right$/,
      () => t('The configuration of the server grants that right.'),
    ],
    [/^the plugin has not told what it is yet$/, () => t('The plugin has not told what it is yet.')],
  ];

  function message(text) {
    for (const [pattern, make] of MESSAGES) {
      const match = pattern.exec(text);
      if (match) return make(match);
    }
    return text;
  }

  // message is the server's message in the wording of the interface, raw the message as the server sent it.
  C.serverMessage = message; // for messages that come inside an answer (the files an archive skipped)

  class ApiError extends Error {
    constructor(status, data) {
      const raw =
        (data && (data.error || data.text)) ||
        (status ? t('Error {status}', { status }) : t('No connection to the server.'));
      super(message(raw));
      this.raw = raw;
      this.status = status;
      this.data = data || {};
    }
  }

  // foreign says whether a failed answer came from something in front of Camus (a proxy, a load balancer, a web
  // application firewall) and not from Camus: Camus answers a request of its API as JSON or as plain text, never with
  // a page of HTML, which those send. "Error 403" alone would send the editor looking in Camus for what Camus never
  // got.
  const foreign = (url, res) =>
    String(url).includes('/_camus/api/') && (res.headers.get('content-type') || '').includes('text/html');

  // foreignError is the error of an answer from in front of Camus (see foreign): who answered, and whom to ask.
  function foreignError(status) {
    const error =
      status >= 500
        ? t(
            'A service in front of Camus, such as a proxy, answered with the error {status}: Camus did not answer, or not in time.',
            { status },
          )
        : t(
            'A service in front of Camus, such as a proxy or a web application firewall, refused the request ({status}): Camus did not get it. Your administrator finds the reason in its log.',
            { status },
          );
    return new ApiError(status, { error, foreign: true });
  }

  // options: signal (an AbortSignal) gives up on the request, which then fails with an ApiError whose data says
  // "aborted"; headers are further headers of the request.
  async function req(method, url, body, { signal, headers } = {}) {
    const init = { method, credentials: 'same-origin', headers: { ...headers }, signal };
    if (body !== undefined) {
      if (typeof Blob !== 'undefined' && body instanceof Blob) {
        init.body = body;
      } else {
        init.body = JSON.stringify(body);
        init.headers['Content-Type'] = 'application/json';
      }
    }
    let res;
    try {
      res = await fetch(url, init);
    } catch {
      if (signal && signal.aborted) throw new ApiError(0, { error: t('Cancelled.'), aborted: true });
      throw new ApiError(0, { error: t('No connection to the server.') });
    }
    if (!res.ok && foreign(url, res)) throw foreignError(res.status);
    const ct = res.headers.get('content-type') || '';
    const data = ct.includes('json') ? await res.json().catch(() => ({})) : { text: await res.text().catch(() => '') };
    if (!res.ok) {
      const err = new ApiError(res.status, data);
      // Session expired or password change required: the UI takes care of it (see app.js)
      if (res.status === 401 && C.onUnauthorized) C.onUnauthorized();
      if (res.status === 403 && data && data.code === 'password_change_required' && C.onPasswordChange)
        C.onPasswordChange();
      throw err;
    }
    return data;
  }

  // stream posts body (JSON, or a file as it is) to url and reads the answer a line of JSON at a time as it arrives
  // (application/x-ndjson), handing each line to onLine; it fails like req, and signal gives up on it the same way.
  async function stream(url, body, onLine, signal) {
    const file = typeof Blob !== 'undefined' && body instanceof Blob;
    const fail = () => {
      throw new ApiError(
        0,
        signal && signal.aborted
          ? { error: t('Cancelled.'), aborted: true }
          : { error: t('No connection to the server.') },
      );
    };
    let res;
    try {
      res = await fetch(url, {
        method: 'POST',
        credentials: 'same-origin',
        headers: file ? {} : { 'Content-Type': 'application/json' },
        body: file ? body : JSON.stringify(body),
        signal,
      });
    } catch {
      fail();
    }
    if (!res.ok) {
      if (foreign(url, res)) throw foreignError(res.status);
      const data = await res.json().catch(() => ({}));
      if (res.status === 401 && C.onUnauthorized) C.onUnauthorized();
      throw new ApiError(res.status, data);
    }
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buffer = '';
    for (;;) {
      let chunk;
      try {
        chunk = await reader.read();
      } catch {
        fail();
      }
      if (chunk.done) break;
      buffer += decoder.decode(chunk.value, { stream: true });
      let end;
      while ((end = buffer.indexOf('\n')) >= 0) {
        const line = buffer.slice(0, end).trim();
        buffer = buffer.slice(end + 1);
        if (line) onLine(JSON.parse(line));
      }
    }
    if (buffer.trim()) onLine(JSON.parse(buffer));
  }

  // Passkeys (WebAuthn): the options of the server carry their binary values in base64url, and so does the answer of
  // the browser that goes back.
  const passkeysWork = !!(window.PublicKeyCredential && navigator.credentials);
  const fromB64 = (s) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0));
  const toB64 = (buffer) =>
    btoa(String.fromCharCode(...new Uint8Array(buffer)))
      .replace(/\+/g, '-')
      .replace(/\//g, '_')
      .replace(/=+$/, '');

  // makePasskey has the browser make a passkey for the options of the server, and returns its answer.
  async function makePasskey(options) {
    const credential = await navigator.credentials.create({
      publicKey: {
        ...options,
        challenge: fromB64(options.challenge),
        user: { ...options.user, id: fromB64(options.user.id) },
        excludeCredentials: (options.excludeCredentials || []).map((c) => ({ ...c, id: fromB64(c.id) })),
      },
    });
    const reply = credential.response;
    return {
      id: credential.id,
      type: credential.type,
      response: {
        clientDataJSON: toB64(reply.clientDataJSON),
        attestationObject: toB64(reply.attestationObject),
        transports: reply.getTransports ? reply.getTransports() : [],
      },
    };
  }

  // passkeyRefused says why the browser made no passkey: cancelled (or timed out: browsers do not tell the two apart),
  // one the account has already, or not at this address.
  function passkeyRefused(e) {
    switch (e && e.name) {
      case 'NotAllowedError':
      case 'AbortError':
        return t('The passkey was cancelled or took too long.');
      case 'InvalidStateError':
        return t('This passkey is added already.');
      case 'SecurityError':
        return t('Passkeys do not work at this address.');
      default:
        return t('The browser could not make a passkey.');
    }
  }

  const API_BASE = '/_camus/api';
  const qs = (o) => {
    const p = new URLSearchParams();
    for (const [k, v] of Object.entries(o || {})) if (v !== undefined && v !== null && v !== '') p.set(k, v);
    const s = p.toString();
    return s ? '?' + s : '';
  };

  const api = {
    ApiError,
    message,
    // a request of any route of the API (path below /_camus/api), for the views a program adds (see C.addView)
    request: (method, path, body) => req(method, API_BASE + path, body),
    me: () => req('GET', API_BASE + '/me'),
    saveSettings: (settings) => req('PATCH', API_BASE + '/me/settings', settings),
    createFolder: (path) => req('POST', API_BASE + '/folders', { path }),
    deleteFolder: (path, dryRun) => req('POST', API_BASE + '/folders/delete', { path, dry_run: !!dryRun }),
    // several pages, files and folders at once (see deletion_api.go)
    deleteFiles: (paths, dryRun) => req('POST', API_BASE + '/files/delete', { paths, dry_run: !!dryRun }),
    folders: (site) => req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/folders'),
    // the language versions of the pages and folders of a site, and making a translation (translations_api.go)
    translations: (site) => req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/translations'),
    translate: (body) => req('POST', API_BASE + '/translations', body),
    deleteOriginal: (body) => req('POST', API_BASE + '/translations/delete', body),
    // the AI assistance (ai_api.go); signal gives up on a request
    pretranslate: (body, signal) => req('POST', API_BASE + '/ai/pretranslate', body, { signal }),
    aiWrite: (body, signal) => req('POST', API_BASE + '/ai/write', body, { signal }),
    // the value of a field of a channel for a page: {path, channel, field, page} → {value}
    aiSuggest: (body, signal) => req('POST', API_BASE + '/ai/suggest', body, { signal }),
    // the note of a release from what it changes: {sites, paths, with_files, lang} → {text}
    aiReleaseNote: (body, signal) => req('POST', API_BASE + '/ai/release-note', body, { signal }),
    // writes the text to enter for an entry of the sheet of a channel (see channels.js) → {text, value}
    aiSheet: (body, signal) => req('POST', API_BASE + '/ai/sheet', body, { signal }),
    // the help assistant: onLine gets {sources}, {delta} for each piece of the answer, then {done} or {error}
    aiHelp: (body, onLine, signal) => stream(API_BASE + '/ai/help', body, onLine, signal),
    aiDescribe: (site, rel, body, signal) =>
      req(
        'POST',
        API_BASE + '/sites/' + encodeURIComponent(site) + '/ai/describe' + encPath('/' + rel.replace(/^\/+/, '')),
        body,
        { signal },
      ),
    aiFocus: (site, rel, body, signal) =>
      req(
        'POST',
        API_BASE + '/sites/' + encodeURIComponent(site) + '/ai/focus' + encPath('/' + rel.replace(/^\/+/, '')),
        body,
        { signal },
      ),
    copyFiles: (body) => req('POST', API_BASE + '/files/copy', body),
    moveFiles: (body) => req('POST', API_BASE + '/files/move', body),
    users: () => req('GET', API_BASE + '/users'),
    createUser: (body) => req('POST', API_BASE + '/users', body),
    updateUser: (name, body) => req('PATCH', API_BASE + '/users/' + encodeURIComponent(name), body),
    resetPassword: (name) => req('POST', API_BASE + '/users/' + encodeURIComponent(name) + '/reset-password'),
    resetSecondFactor: (name) => req('DELETE', API_BASE + '/users/' + encodeURIComponent(name) + '/second-factor'),
    deleteUser: (name) => req('DELETE', API_BASE + '/users/' + encodeURIComponent(name)),
    userSessions: (name) => req('GET', API_BASE + '/users/' + encodeURIComponent(name) + '/sessions'),
    endUserSession: (name, id) =>
      req('DELETE', API_BASE + '/users/' + encodeURIComponent(name) + '/sessions/' + encodeURIComponent(id)),
    endUserSessions: (name) => req('DELETE', API_BASE + '/users/' + encodeURIComponent(name) + '/sessions'),
    userTokens: (name) => req('GET', API_BASE + '/users/' + encodeURIComponent(name) + '/tokens'),
    revokeUserToken: (name, id) =>
      req('DELETE', API_BASE + '/users/' + encodeURIComponent(name) + '/tokens/' + encodeURIComponent(id)),
    groups: () => req('GET', API_BASE + '/groups'),
    createGroup: (body) => req('POST', API_BASE + '/groups', body),
    updateGroup: (name, body) => req('PATCH', API_BASE + '/groups/' + encodeURIComponent(name), body),
    deleteGroup: (name) => req('DELETE', API_BASE + '/groups/' + encodeURIComponent(name)),
    visitors: (site) => req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/visitors'),
    inviteVisitor: (site, body) => req('POST', API_BASE + '/sites/' + encodeURIComponent(site) + '/visitors', body),
    updateVisitor: (site, id, body) =>
      req('PATCH', API_BASE + '/sites/' + encodeURIComponent(site) + '/visitors/' + encodeURIComponent(id), body),
    reinviteVisitor: (site, id) =>
      req(
        'POST',
        API_BASE + '/sites/' + encodeURIComponent(site) + '/visitors/' + encodeURIComponent(id) + '/invitation',
      ),
    approveVisitor: (site, id, body) =>
      req(
        'POST',
        API_BASE + '/sites/' + encodeURIComponent(site) + '/visitors/' + encodeURIComponent(id) + '/approval',
        body,
      ),
    deleteVisitor: (site, id) =>
      req('DELETE', API_BASE + '/sites/' + encodeURIComponent(site) + '/visitors/' + encodeURIComponent(id)),
    // a publisher takes a passkey or a service away from a visitor (visitors_api.go)
    takeVisitorPasskey: (site, id, passkey) =>
      req(
        'DELETE',
        API_BASE +
          '/sites/' +
          encodeURIComponent(site) +
          '/visitors/' +
          encodeURIComponent(id) +
          '/passkeys/' +
          encodeURIComponent(passkey),
      ),
    takeVisitorService: (site, id, provider) =>
      req(
        'DELETE',
        API_BASE +
          '/sites/' +
          encodeURIComponent(site) +
          '/visitors/' +
          encodeURIComponent(id) +
          '/services/' +
          encodeURIComponent(provider),
      ),
    subscriptions: (site) => req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/subscriptions'),
    subscribers: (site, list) =>
      req(
        'GET',
        API_BASE + '/sites/' + encodeURIComponent(site) + '/subscriptions/subscribers?list=' + encodeURIComponent(list),
      ),
    subscriptionSample: (site, list) =>
      req(
        'GET',
        API_BASE + '/sites/' + encodeURIComponent(site) + '/subscriptions/sample?list=' + encodeURIComponent(list),
      ),
    // the same e-mail as a page of its own, for a frame (see C.mailSample)
    subscriptionSampleFrame: (site, list) =>
      API_BASE +
      '/sites/' +
      encodeURIComponent(site) +
      '/subscriptions/sample?' +
      new URLSearchParams({ list, as: 'html' }),
    sendSubscriptionSample: (site, list) =>
      req('POST', API_BASE + '/sites/' + encodeURIComponent(site) + '/subscriptions/sample', { list }),
    // what the check of accessibility finds on a page (its resource path), as the user's drafts have it
    accessibility: (p) => req('GET', API_BASE + '/accessibility' + encPath(p)),
    // the report of a site: its pages with findings; and its address as CSV, for a link that downloads it
    accessibilityReport: (site) => req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/accessibility'),
    accessibilityReportCSV: (site) => API_BASE + '/sites/' + encodeURIComponent(site) + '/accessibility?format=csv',
    // a page as an entry of the newsletters it is one of (page: its resource path): what became of it, and its e-mail
    issueStates: (site, page) =>
      req(
        'GET',
        API_BASE + '/sites/' + encodeURIComponent(site) + '/subscriptions/issue?page=' + encodeURIComponent(page),
      ),
    issueSample: (site, page, list) =>
      req(
        'GET',
        API_BASE +
          '/sites/' +
          encodeURIComponent(site) +
          '/subscriptions/issue/sample?' +
          new URLSearchParams({ page, list }),
      ),
    issueSampleFrame: (site, page, list) =>
      API_BASE +
      '/sites/' +
      encodeURIComponent(site) +
      '/subscriptions/issue/sample?' +
      new URLSearchParams({ page, list, as: 'html' }),
    sendIssueSample: (site, page, list) =>
      req('POST', API_BASE + '/sites/' + encodeURIComponent(site) + '/subscriptions/issue/sample', { page, list }),
    removeSubscriber: (site, list, email) =>
      req(
        'DELETE',
        API_BASE +
          '/sites/' +
          encodeURIComponent(site) +
          '/subscriptions/subscribers?list=' +
          encodeURIComponent(list) +
          '&email=' +
          encodeURIComponent(email),
      ),
    forms: (site) => req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/forms'),
    formEntries: (site, page) =>
      req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/forms/entries?' + new URLSearchParams({ page })),
    // the same entries as a CSV file, for a link that downloads it
    formEntriesCSV: (site, page) =>
      API_BASE +
      '/sites/' +
      encodeURIComponent(site) +
      '/forms/entries?' +
      new URLSearchParams({ page, format: 'csv' }),
    // the file number n of an entry, for a link that downloads it
    formFile: (site, page, id, n) =>
      API_BASE +
      '/sites/' +
      encodeURIComponent(site) +
      '/forms/file?' +
      new URLSearchParams({ page, id, n: String(n) }),
    // an entry (id), without id every entry of the page
    deleteFormEntries: (site, page, id) =>
      req(
        'DELETE',
        API_BASE +
          '/sites/' +
          encodeURIComponent(site) +
          '/forms/entries?' +
          new URLSearchParams(id ? { page, id } : { page }),
      ),
    // the comments of the visitors of a site (see view-comments.js): in a state, decided about, deleted, answered
    comments: (site, state) =>
      req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/comments?' + new URLSearchParams({ state })),
    moderateComment: (site, id, body) =>
      req('PATCH', API_BASE + '/sites/' + encodeURIComponent(site) + '/comments/' + encodeURIComponent(id), body),
    deleteVisitorComment: (site, id, page) =>
      req(
        'DELETE',
        API_BASE +
          '/sites/' +
          encodeURIComponent(site) +
          '/comments/' +
          encodeURIComponent(id) +
          '?' +
          new URLSearchParams({ page }),
      ),
    replyToComment: (site, id, body) =>
      req(
        'POST',
        API_BASE + '/sites/' + encodeURIComponent(site) + '/comments/' + encodeURIComponent(id) + '/replies',
        body,
      ),
    blockedWriters: (site) => req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/comments/blocked'),
    setBlockedWriters: (site, writers) =>
      req('PUT', API_BASE + '/sites/' + encodeURIComponent(site) + '/comments/blocked', { writers }),
    changePassword: (current, next) => req('POST', '/_camus/auth/password', { current, new: next }),
    secondFactor: () => req('GET', '/_camus/auth/second-factor'),
    beginSecondFactor: (password) => req('POST', '/_camus/auth/second-factor/begin', { password }),
    confirmSecondFactor: (token, code) => req('POST', '/_camus/auth/second-factor', { token, code }),
    removeSecondFactor: (password) => req('POST', '/_camus/auth/second-factor/remove', { password }),
    passkeysWork,
    makePasskey,
    passkeyRefused,
    beginPasskey: (password) => req('POST', '/_camus/auth/passkey/add/begin', { password }),
    addPasskey: (token, credential, name) => req('POST', '/_camus/auth/passkey/add', { token, credential, name }),
    removePasskey: (id, password) => req('POST', '/_camus/auth/passkey/remove', { id, password }),
    logout: () => req('POST', '/_camus/auth/logout'),
    sessions: () => req('GET', '/_camus/auth/sessions'),
    endSession: (id) => req('POST', '/_camus/auth/sessions/end', { id }),
    endOtherSessions: () => req('POST', '/_camus/auth/sessions/end', { others: true }),
    tokens: () => req('GET', '/_camus/auth/tokens'),
    createToken: (body) => req('POST', '/_camus/auth/tokens', body),
    revokeToken: (id) => req('DELETE', '/_camus/auth/tokens/' + encodeURIComponent(id)),
    authInfo: () => req('GET', '/_camus/auth/info'),
    // the theme's texts in the language of the UI
    sites: () => req('GET', API_BASE + '/sites').then((sites) => sites.map(i18n.localizeSite)),
    // The library (see docs/DAM.md); its files go through the endpoints of a site called "library". null without one.
    library: () =>
      req('GET', API_BASE + '/library').then(i18n.localizeSite, (e) => {
        if (e instanceof ApiError && e.status === 404) return null;
        throw e;
      }),
    changes: (o) => req('GET', API_BASE + '/changes' + qs(o)),
    releaseChanges: (id, o) => req('GET', API_BASE + '/releases/' + encodeURIComponent(id) + '/changes' + qs(o)),
    publish: (body) => req('POST', API_BASE + '/publish', body),
    // the releases being prepared (see preparations_api.go)
    preparations: () => req('GET', API_BASE + '/preparations'),
    // The four-eyes approval (see approvals_api.go): the requests, submitting, and deciding (approve, reject, withdraw,
    // confirm).
    approvals: (o) => req('GET', API_BASE + '/approvals' + qs(o)),
    approval: (id) => req('GET', API_BASE + '/approvals/' + encodeURIComponent(id)),
    // what goes live and what goes off the net at a time: a month, or the next ones (see calendar_api.go)
    calendar: (o) => req('GET', API_BASE + '/calendar' + qs(o)),
    // a redirect, or that what was there is gone, at an address of a site not found (see redirects_api.go)
    createRedirect: (site, body) => req('POST', API_BASE + '/sites/' + encodeURIComponent(site) + '/redirects', body),
    // the e-mails a request sends to the subscribers of newsletters once live (see newsletter_api.go)
    approvalMailings: (id) => req('GET', API_BASE + '/approvals/' + encodeURIComponent(id) + '/mailings'),
    submitApproval: (body) => req('POST', API_BASE + '/approvals', body),
    decideApproval: (id, action, body) =>
      req('POST', API_BASE + '/approvals/' + encodeURIComponent(id) + '/' + action, body || {}),
    releases: () => req('GET', API_BASE + '/releases'),
    activations: () => req('GET', API_BASE + '/activations'),
    liveServers: () => req('GET', API_BASE + '/live-servers'),
    activate: (id, reason) => req('POST', API_BASE + '/releases/' + encodeURIComponent(id) + '/activate', { reason }),
    restore: (id, body) => req('POST', API_BASE + '/releases/' + encodeURIComponent(id) + '/restore', body),
    releaseTree: (id, path) => req('GET', API_BASE + '/releases/' + encodeURIComponent(id) + '/tree' + qs({ path })),
    checkout: (id, prune) =>
      req('POST', API_BASE + '/releases/' + encodeURIComponent(id) + '/checkout' + qs({ prune: prune ? 'true' : '' })),
    listDir: (p) => req('GET', API_BASE + '/resources' + encPath(p.replace(/\/*$/, '/'))),
    deleteResource: (p) => req('DELETE', API_BASE + '/resources' + encPath(p)),
    // the trash: what was deleted, bringing it back, letting it go for good (see trash_api.go)
    trash: () => req('GET', API_BASE + '/trash'),
    restoreTrash: (id) => req('POST', API_BASE + '/trash/' + encodeURIComponent(id) + '/restore', {}),
    removeTrash: (id) => req('DELETE', API_BASE + '/trash/' + encodeURIComponent(id)),
    model: (p, o) => req('GET', API_BASE + '/models' + encPath(p) + qs(o)),
    // the heartbeat of an open editor of a page, and its end (see presence.js); the end goes out even while the
    // window closes
    presence: (p, o) => req('GET', API_BASE + '/presence' + encPath(p) + qs(o)),
    // what the user is told until they dismiss it: that somebody saved a page over their changes (see overwritten.go)
    notices: () => req('GET', API_BASE + '/notices'),
    dismissNotices: (ids) => req('POST', API_BASE + '/notices/dismiss', { ids }),
    presenceLeave: (p, name) => {
      fetch(API_BASE + '/presence' + encPath(p) + qs({ window: name, leave: 1 }), {
        credentials: 'same-origin',
        keepalive: true,
      }).catch(() => {});
    },
    // the pages that name a page in the field of references that a field "referring" of its type is the other end of,
    // and a change of them, which saves the other page at once (see admin/referring_api.go)
    referring: (p, field) => req('GET', API_BASE + '/referring' + qs({ path: p, field })),
    changeReferring: (body) => req('POST', API_BASE + '/referring', body),
    migratePage: (p) => req('POST', API_BASE + '/migrate', { path: p }),
    // what the pages above a page pass on of an area it inherits (see admin/areas_api.go)
    area: (p, name) => req('GET', API_BASE + '/areas' + encPath(p) + '?area=' + encodeURIComponent(name)),
    // The states of a page (see history_api.go), the page as it was saved with the content of a SHA-256 (where the
    // server keeps it), and as a release holds it.
    history: (p) => req('GET', API_BASE + '/history' + encPath(p)),
    savedModel: (sum, p) => req('GET', API_BASE + '/saves/' + encodeURIComponent(sum) + '/models' + encPath(p)),
    releaseModel: (id, p) => req('GET', API_BASE + '/releases/' + encodeURIComponent(id) + '/models' + encPath(p)),
    // any other file as a release holds it, as text (see the review of a request)
    releaseText: (id, p) => req('GET', api.releaseFileURL(id, p)).then((res) => res.text),
    saveModel: (p, body) => req('PUT', API_BASE + '/models' + encPath(p), body),
    tasks: (o) => req('GET', API_BASE + '/tasks' + qs(o)),
    task: (id) => req('GET', API_BASE + '/tasks/' + encodeURIComponent(id)),
    createTask: (body) => req('POST', API_BASE + '/tasks', body),
    updateTask: (id, body) => req('PATCH', API_BASE + '/tasks/' + encodeURIComponent(id), body),
    commentTask: (id, text) => req('POST', API_BASE + '/tasks/' + encodeURIComponent(id) + '/comments', { text }),
    deleteTask: (id) => req('DELETE', API_BASE + '/tasks/' + encodeURIComponent(id)),
    editComment: (id, comment, text) =>
      req('PATCH', API_BASE + '/tasks/' + encodeURIComponent(id) + '/comments/' + encodeURIComponent(comment), {
        text,
      }),
    deleteComment: (id, comment) =>
      req('DELETE', API_BASE + '/tasks/' + encodeURIComponent(id) + '/comments/' + encodeURIComponent(comment)),
    // the preview links (previewlinks_api.go): those of the user that last, or of a page or folder ({path})
    previewLinks: (o) => req('GET', API_BASE + '/preview-links' + qs(o)),
    createPreviewLink: (body) => req('POST', API_BASE + '/preview-links', body),
    deletePreviewLink: (id) => req('DELETE', API_BASE + '/preview-links/' + encodeURIComponent(id)),
    people: () => req('GET', API_BASE + '/people'),
    hints: (o) => req('GET', API_BASE + '/hints' + qs(o)),
    dismissHint: (subject, hint) => req('POST', API_BASE + '/hints/dismiss', { subject, hint }),
    restoreHint: (subject, hint) => req('POST', API_BASE + '/hints/restore', { subject, hint }),
    drafts: () => req('GET', API_BASE + '/drafts'),
    // the pages a query finds in the working tree, what visitors searched for, and the search of the live sites
    // (search_api.go)
    search: (params) => req('GET', API_BASE + '/search' + qs(params)),
    searchStatistics: (params) => req('GET', API_BASE + '/search/statistics' + qs(params)),
    liveSearch: () => req('GET', API_BASE + '/search/live'),
    // the words the search of a site takes for one another, and setting them (synonyms_api.go)
    synonyms: (site) => req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/synonyms'),
    setSynonyms: (site, body) => req('PUT', API_BASE + '/sites/' + encodeURIComponent(site) + '/synonyms', body),
    // the visitor statistics of the live sites: ?days=, ?site=, ?path= (analytics_api.go)
    analytics: (params) => req('GET', API_BASE + '/analytics' + qs(params)),
    // the address of a list of the statistics as CSV (list: pages, entries, …), for a link to download it
    analyticsCSV: (params, list) => API_BASE + '/analytics' + qs({ ...params, format: 'csv', list }),
    setGoals: (site, body) => req('PUT', API_BASE + '/analytics/goals' + qs({ site }), body),
    setAnalyticsScript: (site, body) => req('PUT', API_BASE + '/analytics/script' + qs({ site }), body),
    rebuildSearch: (body) => req('POST', API_BASE + '/search/rebuild', body),
    saveDraft: (body) => req('POST', API_BASE + '/drafts/save', body),
    discardDraft: (p) => req('POST', API_BASE + '/drafts/discard', { path: p }),
    // undoes the last change of the user's draft of a page (back), or does the change undone last again: {version,
    // draft, undo, redo}
    stepDraft: (p, back, version) =>
      req('POST', API_BASE + '/drafts/' + (back ? 'undo' : 'redo'), { path: p, version }),
    // the merge of the user's draft with what was saved since it began: proposed, and saved ({path, state, choices})
    draftMergeProposal: (p) => req('GET', API_BASE + '/drafts/merge?path=' + encodeURIComponent(p)),
    mergeDraft: (body) => req('POST', API_BASE + '/drafts/merge', body),
    convert: (body) => req('POST', API_BASE + '/convert', body),
    pages: (site) => req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/pages'),
    media: (site) => req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/media'),
    // The metadata of a file or folder (site-relative path) and the tags of a site (see meta_api.go).
    meta: (site, rel) =>
      req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/meta' + encPath('/' + rel.replace(/^\/+/, ''))),
    saveMeta: (site, rel, meta, version) =>
      req('PUT', API_BASE + '/sites/' + encodeURIComponent(site) + '/meta' + encPath('/' + rel.replace(/^\/+/, '')), {
        meta,
        version,
      }),
    tags: (site) => req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/tags'),
    // Who may see the pages and files of a site on the live server (see access_api.go): every setting, or (query path,
    // folder) who may see one address; and the setting of the whole site (null: none).
    access: (site, o) => req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/access' + qs(o)),
    setSiteAccess: (site, access) =>
      req('PUT', API_BASE + '/sites/' + encodeURIComponent(site) + '/access', { access }),
    // From when the live site shows none of the pages and files of a site, as its settings say it ("" for none), and
    // setting it (null: none).
    siteOffline: (site) => req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/offline'),
    setSiteOffline: (site, offlineAt) =>
      req('PUT', API_BASE + '/sites/' + encodeURIComponent(site) + '/offline', { offline_at: offlineAt }),
    // What files say about themselves (IPTC/XMP), taken into the empty fields of their metadata, and what the media of
    // a site lack (see media_api.go).
    takeEmbedded: (site, paths) =>
      req('POST', API_BASE + '/sites/' + encodeURIComponent(site) + '/embedded', { paths }),
    mediaNotices: (site) => req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/media-notices'),
    changeTags: (site, paths, add, remove) =>
      req('POST', API_BASE + '/sites/' + encodeURIComponent(site) + '/tags', {
        paths,
        add: add || [],
        remove: remove || [],
      }),
    // query "duplicates=refuse": a file whose content is there already is not stored (409 with the duplicates)
    uploadMedia: (site, rel, file, query) =>
      req(
        'PUT',
        API_BASE +
          '/sites/' +
          encodeURIComponent(site) +
          '/media' +
          encPath('/' + rel.replace(/^\/+/, '')) +
          (query ? '?' + query : ''),
        file,
      ),
    // The import of a site from WordPress (see wordpress_api.go): source is the file of its export (or a ZIP archive
    // with its uploads) or {address, user, password} of a site that is online; onLine gets every line of the answer.
    importWordPress: (site, source, query, onLine) =>
      stream(
        API_BASE + '/sites/' + encodeURIComponent(site) + '/import/wordpress' + (query ? '?' + query : ''),
        source,
        onLine,
      ),
    // The import of a site from TYPO3 (see typo3_api.go): source is the file of its export (or a ZIP archive with it,
    // the folder of its files and the configuration of the site); onLine gets every line of the answer.
    importTYPO3: (site, source, query, onLine) =>
      stream(
        API_BASE + '/sites/' + encodeURIComponent(site) + '/import/typo3' + (query ? '?' + query : ''),
        source,
        onLine,
      ),
    // The import of an export of Camus into a site (see siteexport_api.go): source is the ZIP archive of the export;
    // onLine gets every line of the answer.
    importCamus: (site, source, query, onLine) =>
      stream(
        API_BASE + '/sites/' + encodeURIComponent(site) + '/import/camus' + (query ? '?' + query : ''),
        source,
        onLine,
      ),
    // Where the export of a site is downloaded: a ZIP archive (see siteexport_api.go).
    exportURL: (site) => API_BASE + '/sites/' + encodeURIComponent(site) + '/export',
    // A ZIP archive unpacked into a folder: {uploaded, skipped} (see zip_api.go)
    unpack: (site, folder, file, query) =>
      req(
        'POST',
        API_BASE +
          '/sites/' +
          encodeURIComponent(site) +
          '/unpack' +
          encPath('/' + folder.replace(/^\/+/, '')) +
          (query ? '?' + query : ''),
        file,
      ),
    // An image as the editor sees it ({width, height, format, lossy}), and a new image cut out of it and shrunk (see
    // imageedit_api.go): body {crop: {x, y, width, height}, width, height, format, target}
    imageInfo: (site, rel) =>
      req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/image' + encPath('/' + rel.replace(/^\/+/, ''))),
    editImage: (site, rel, body) =>
      req(
        'POST',
        API_BASE + '/sites/' + encodeURIComponent(site) + '/image' + encPath('/' + rel.replace(/^\/+/, '')),
        body,
      ),
    // How much the media of a site take, and its quota (0: none)
    storage: (site) => req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/storage'),
    // Fields of the metadata of many files at once (not the tags)
    changeMeta: (site, paths, set, unset) =>
      req('POST', API_BASE + '/sites/' + encodeURIComponent(site) + '/meta', {
        paths,
        set: set || {},
        unset: unset || [],
      }),
    themes: () => req('GET', API_BASE + '/themes'),
    uploadTheme: (name, file, confirm) =>
      req('PUT', API_BASE + '/themes/' + encodeURIComponent(name) + (confirm ? '?confirm=true' : ''), file),
    themeInfo: (name) => req('GET', API_BASE + '/themes/' + encodeURIComponent(name)),
    saveSiteConfig: (site, body) => req('PUT', API_BASE + '/sites/' + encodeURIComponent(site) + '/config', body),
    extensions: () => req('GET', API_BASE + '/extensions'),
    uploadExtension: (name, file, confirm) =>
      req('PUT', API_BASE + '/extensions/' + encodeURIComponent(name) + (confirm ? '?confirm=true' : ''), file),
    removeExtension: (name) => req('DELETE', API_BASE + '/extensions/' + encodeURIComponent(name)),
    // The page types of the installation (types_api.go): listing them, making an extension for types of one's own
    // ({name, title, description, sites}) and saving its types.yaml ({types, extend, translations, version, force}).
    types: () => req('GET', API_BASE + '/types'),
    makeExtension: (body) => req('POST', API_BASE + '/extensions', body),
    saveTypes: (name, body) => req('PUT', API_BASE + '/extensions/' + encodeURIComponent(name) + '/types', body),
    removeTheme: (name) => req('DELETE', API_BASE + '/themes/' + encodeURIComponent(name)),
    // The language packs (languages_api.go): those built in and those of /languages, uploading and removing one
    languages: () => req('GET', API_BASE + '/languages'),
    uploadLanguage: (code, file) => req('PUT', API_BASE + '/languages/' + encodeURIComponent(code), file),
    removeLanguage: (code) => req('DELETE', API_BASE + '/languages/' + encodeURIComponent(code)),
    // Translating Camus text by text (languagetexts_api.go): the texts of a part with what the language and the one
    // beside it have, one text saved (change: key, text, was), the formats and language.yaml as a whole
    languageTexts: (code, part, reference) =>
      req(
        'GET',
        API_BASE + '/languages/' + encodeURIComponent(code) + '/texts?' + new URLSearchParams({ part, reference }),
      ),
    saveLanguageText: (code, part, change) =>
      req('PUT', API_BASE + '/languages/' + encodeURIComponent(code) + '/texts/' + encodeURIComponent(part), change),
    languageFormats: (code) => req('GET', API_BASE + '/languages/' + encodeURIComponent(code) + '/formats'),
    saveLanguageFormats: (code, yaml) =>
      req('PUT', API_BASE + '/languages/' + encodeURIComponent(code) + '/formats', { yaml }),
    saveLanguageInfo: (code, info) => req('PUT', API_BASE + '/languages/' + encodeURIComponent(code) + '/info', info),
    // The catalog (administrators, see catalog_api.go): what the sources offer, and installing a version of a package
    // ({source, name, version, confirm}).
    catalog: () => req('GET', API_BASE + '/catalog'),
    // what the catalogs say now of the packages installed from them: an update, a version withdrawn (catalog_news.go)
    catalogNews: () => req('GET', API_BASE + '/catalog/news'),
    installPackage: (body) => req('POST', API_BASE + '/catalog/install', body),
    // switches a version its catalog switched off on again, with a reason, or off again (catalog_switchoff.go)
    switchPackage: (body) => req('PUT', API_BASE + '/catalog/switched-off', body),
    // has the AI service review a version of a package of a catalog, and reads a review kept (catalog_review.go)
    reviewPackage: (body) => req('POST', API_BASE + '/catalog/review', body),
    packageReview: (sha256) => req('GET', API_BASE + '/catalog/review' + qs({ sha256 })),
    // The site store (administrators): the definitions of the sites (see view-sites.js).
    siteStore: () => req('GET', API_BASE + '/site-store'),
    // The people of a site: its managers and editors (see sitepeople_api.go).
    sitePeople: (site) => req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/people'),
    saveSitePeople: (site, body) => req('PUT', API_BASE + '/sites/' + encodeURIComponent(site) + '/people', body),
    // The people of a part of a site: a folder, a page or a file with people of its own (see partpeople_api.go).
    partPeople: (site, path) =>
      req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/part-people?path=' + encodeURIComponent(path)),
    savePartPeople: (site, body) => req('PUT', API_BASE + '/sites/' + encodeURIComponent(site) + '/part-people', body),
    // Which of the references lead into a hidden part of the site the user does not see ({unseen: [...]}).
    unseenRefs: (site, refs) => req('POST', API_BASE + '/sites/' + encodeURIComponent(site) + '/unseen', { refs }),
    createSite: (body) => req('POST', API_BASE + '/site-store', body),
    updateSite: (name, body) => req('PUT', API_BASE + '/site-store/' + encodeURIComponent(name), body),
    renameSite: (name, to, dryRun) =>
      req('POST', API_BASE + '/site-store/' + encodeURIComponent(name) + '/rename', { name: to, dry_run: !!dryRun }),
    deleteSite: (name, body) => req('POST', API_BASE + '/site-store/' + encodeURIComponent(name) + '/delete', body),
    gc: (body) => req('POST', API_BASE + '/gc', body),
    // The plugins of the server (see view-plugins.js): what each offers, the actions for a site that uses one, and for
    // the administrators the events that wait for a plugin or that it did not take.
    plugins: () => req('GET', API_BASE + '/plugins'),
    pluginEvents: (name) => req('GET', API_BASE + '/plugins/' + encodeURIComponent(name) + '/events'),
    retryPluginEvent: (name, id) =>
      req('POST', API_BASE + '/plugins/' + encodeURIComponent(name) + '/events/' + encodeURIComponent(id) + '/retry'),
    discardPluginEvent: (name, id) =>
      req('DELETE', API_BASE + '/plugins/' + encodeURIComponent(name) + '/events/' + encodeURIComponent(id)),
    // a right of a plugin, granted as it asks for it now or withdrawn; both answer {rights} (see rights.go)
    grantPluginRight: (name, right) =>
      req('PUT', API_BASE + '/plugins/' + encodeURIComponent(name) + '/rights/' + encodeURIComponent(right)),
    withdrawPluginRight: (name, right) =>
      req('DELETE', API_BASE + '/plugins/' + encodeURIComponent(name) + '/rights/' + encodeURIComponent(right)),
    // body: {params}, and for an action of a page {page}: its resource path
    runPluginAction: (site, name, action, body) =>
      req(
        'POST',
        API_BASE +
          '/sites/' +
          encodeURIComponent(site) +
          '/plugins/' +
          encodeURIComponent(name) +
          '/actions/' +
          encodeURIComponent(action),
        body,
      ),
    // a view of a plugin for the site, or its card on the dashboard, asked for with the parameters of its address and
    // the language of the UI, for the plugin's own texts: {count, alert, blocks} (see plugin-views.js)
    pluginView: (site, name, view, { params, card } = {}) =>
      req(
        'GET',
        API_BASE +
          '/sites/' +
          encodeURIComponent(site) +
          '/plugins/' +
          encodeURIComponent(name) +
          '/views/' +
          encodeURIComponent(view) +
          (card ? '/card' : '') +
          (params && Object.keys(params).length ? '?' + new URLSearchParams(params) : ''),
        undefined,
        { headers: { 'Accept-Language': i18n.lang } },
      ),
    // what the plugins of the site noted on a page, and their actions for it (see C.pluginStrip)
    pagePlugins: (site, page) =>
      req(
        'GET',
        API_BASE + '/sites/' + encodeURIComponent(site) + '/plugins/page?' + new URLSearchParams({ path: page }),
      ),
    // the channels for a page or a folder (its resource path), and the pages sent to them (see channels.js)
    channels: (site, path) =>
      req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/channels?' + new URLSearchParams({ path })),
    channelsOverview: (site) => req('GET', API_BASE + '/sites/' + encodeURIComponent(site) + '/channels/overview'),
    // keeps a revised text to enter for an entry of the sheet of a channel on a page (its resource path) → {note}
    reviseSheet: (site, plugin, path, body) =>
      req(
        'PUT',
        API_BASE +
          '/sites/' +
          encodeURIComponent(site) +
          '/channels/' +
          encodeURIComponent(plugin) +
          '/sheet?' +
          new URLSearchParams({ path }),
        body,
      ),
    // drops what a channel noted on a page (publishers; a page that is gone there)
    forgetChannelNote: (site, plugin, address) =>
      req(
        'DELETE',
        API_BASE +
          '/sites/' +
          encodeURIComponent(site) +
          '/channels/' +
          encodeURIComponent(plugin) +
          '/notes?' +
          new URLSearchParams({ address }),
      ),
    // sends a channel every page sent to it once more, so that it notes them anew (publishers)
    resendChannel: (site, plugin) =>
      req(
        'POST',
        API_BASE + '/sites/' + encodeURIComponent(site) + '/channels/' + encodeURIComponent(plugin) + '/resend',
        {},
      ),
    // The workspaces (see view-workspaces.js): those the user may work in, defining them (publishers), choosing the one
    // to work in ("": the working tree), and what one changed.
    workspaces: () => req('GET', API_BASE + '/workspaces'),
    createWorkspace: (body) => req('POST', API_BASE + '/workspaces', body),
    updateWorkspace: (name, body) => req('PUT', API_BASE + '/workspaces/' + encodeURIComponent(name), body),
    deleteWorkspace: (name, dryRun) =>
      req('DELETE', API_BASE + '/workspaces/' + encodeURIComponent(name) + qs({ dry_run: dryRun ? 'true' : '' })),
    chooseWorkspace: (name) => req('PUT', API_BASE + '/workspace', { name }),
    workspaceChanges: (name) => req('GET', API_BASE + '/workspaces/' + encodeURIComponent(name) + '/changes'),
    discardWorkspace: (name, paths) =>
      req('POST', API_BASE + '/workspaces/' + encodeURIComponent(name) + '/discard', { paths }),
    resolveWorkspace: (name, path, keep) =>
      req('POST', API_BASE + '/workspaces/' + encodeURIComponent(name) + '/resolve', { path, keep }),
    // a merge with the live version, or (tree) with the working tree
    workspaceMergeProposal: (name, path, tree) =>
      req(
        'GET',
        API_BASE +
          '/workspaces/' +
          encodeURIComponent(name) +
          '/merge?path=' +
          encodeURIComponent(path) +
          (tree ? '&with=tree' : ''),
      ),
    // {path, state, choices, with: 'live' | 'tree'}
    mergeWorkspace: (name, merge) =>
      req('POST', API_BASE + '/workspaces/' + encodeURIComponent(name) + '/merge', merge),
    takeWorkspace: (name, paths, overwrite) =>
      req('POST', API_BASE + '/workspaces/' + encodeURIComponent(name) + '/take', { paths, overwrite }),
  };

  // Preview and media URLs of the editorial UI (the site is chosen explicitly).
  api.previewURL = (site, publicPath, query) =>
    '/_camus/preview/' + encodeURIComponent(site) + encPath(publicPath || '/') + (query ? '?' + query : '');
  // A file as a release holds it, as it is (see history_api.go).
  // A picture or an icon of a package of a catalog, through the editorial server (see catalog.js).
  api.catalogImageURL = (source, address) => API_BASE + '/catalog/image' + qs({ source, url: address });
  // The template of a language pack to translate Camus into the language code (a ZIP, see langpack.Template).
  api.languageTemplateURL = (code) => API_BASE + '/languages/' + encodeURIComponent(code) + '/template';
  api.releaseFileURL = (release, p) => API_BASE + '/releases/' + encodeURIComponent(release) + '/files' + encPath(p);
  // A page as a release holds it, with the theme of that release (see the history of a page).
  api.releasePreviewURL = (release, site, publicPath) =>
    '/_camus/preview-release/' +
    encodeURIComponent(release) +
    '/' +
    encodeURIComponent(site) +
    encPath(publicPath || '/');

  // The real view of a page, for direct editing. It usually opens on the site's own host, where this browser may not
  // have chosen a language: the fragment carries the choice there (i18n.js takes it over; redirects keep the fragment,
  // and it never reaches the server).
  C.openURL = (site, publicPath) =>
    '/_camus/open/' + encodeURIComponent(site) + encPath(publicPath || '/') + '#camus-lang=' + i18n.lang;

  C.api = api;
})();
