// The folders of a list of files, for choosing a file by its folder: the picker of the form (pickers.js) and that of
// the page (inline/image.js). They are made from the paths of the files, so nothing but the list is needed; a folder
// that holds no file anywhere below it is not there.
//
// C.fileTree.comparePaths(a, b): the order of paths a person expects, folder by folder: "Bild 2" before "Bild 10",
// capitals and small letters together, "Ä" with the "A"; a folder before what is in it.
// C.fileTree.compareNames(a, b): two names, such as the titles of pages, in the same order, each as a whole: a slash in
// a title divides nothing.
// C.fileTree.of(items, {pathOf, order}): the folders of items (each with a path such as "/media/team/anna.jpg", or the
// one pathOf(item) gives), in the order of a tree: {folders: [{path, name, depth, parent, subfolders, files, total}],
// filesIn(folder)}. files is how many items are directly in the folder, total how many are in it and below it,
// subfolders how many folders are directly in it; the root "/" comes first, has depth 0 and no parent (null).
// filesIn(folder) gives the items directly in a folder, in the order of comparePaths (or of order).
// C.fileTree.wayTo(folder): the folder and the folders it is in, up to the root.
// C.fileTree.parentOf(path): the folder a path is in ("/" for "/logo.png").
// C.fileTree.compareFolders(a, b): two folders in the order of a tree: a folder before what is in it.
(function () {
  'use strict';
  const C = (window.Camus = window.Camus || {});

  const parentOf = (p) => p.slice(0, p.lastIndexOf('/')) || '/';
  const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });

  function comparePaths(a, b) {
    const left = a.split('/'),
      right = b.split('/');
    for (let i = 0; i < Math.min(left.length, right.length); i++) {
      if (left[i] === right[i]) continue;
      // a folder before the files beside it: the one whose path goes on is a folder here
      const folderLeft = i < left.length - 1,
        folderRight = i < right.length - 1;
      if (folderLeft !== folderRight) return folderLeft ? -1 : 1;
      return collator.compare(left[i], right[i]) || (left[i] < right[i] ? -1 : 1);
    }
    return left.length - right.length;
  }

  // A title is a name, not a path: the slash of "Before/after" divides nothing, so the title is no folder that would
  // come before the files beside it.
  const compareNames = (a, b) => collator.compare(a, b) || (a < b ? -1 : a > b ? 1 : 0);

  // two folders: a folder before what is in it, then by name as above
  const segmentsOf = (folder) => (folder === '/' ? [] : folder.slice(1).split('/'));
  function compareFolders(a, b) {
    const left = segmentsOf(a),
      right = segmentsOf(b);
    for (let i = 0; i < Math.min(left.length, right.length); i++)
      if (left[i] !== right[i]) return collator.compare(left[i], right[i]) || (left[i] < right[i] ? -1 : 1);
    return left.length - right.length;
  }

  function of(items, { pathOf = (item) => item.path, order = null } = {}) {
    const byFolder = new Map(); // folder → its files
    for (const item of [...items].sort(order || ((x, y) => comparePaths(pathOf(x), pathOf(y))))) {
      const folder = parentOf(pathOf(item));
      if (!byFolder.has(folder)) byFolder.set(folder, []);
      byFolder.get(folder).push(item);
    }
    const total = new Map([['/', 0]]);
    for (const [folder, files] of byFolder)
      for (let at = folder; ; at = parentOf(at)) {
        total.set(at, (total.get(at) || 0) + files.length);
        if (at === '/') break;
      }
    const subfolders = new Map();
    for (const path of total.keys())
      if (path !== '/') subfolders.set(parentOf(path), (subfolders.get(parentOf(path)) || 0) + 1);
    const folders = [...total.keys()].sort(compareFolders).map((path) => ({
      path,
      name: path === '/' ? '/' : path.slice(path.lastIndexOf('/') + 1),
      depth: path === '/' ? 0 : path.split('/').length - 1,
      parent: path === '/' ? null : parentOf(path),
      subfolders: subfolders.get(path) || 0,
      files: (byFolder.get(path) || []).length,
      total: total.get(path),
    }));
    return { folders, filesIn: (folder) => byFolder.get(folder) || [] };
  }

  function wayTo(folder) {
    const way = [folder];
    for (let at = folder; at !== '/';) way.push((at = parentOf(at)));
    return way;
  }

  C.fileTree = { comparePaths, compareNames, compareFolders, of, parentOf, wayTo };
})();
