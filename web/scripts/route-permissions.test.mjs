import { expect, test } from 'vitest';
import { routePermissions, routePermissionsModule } from './route-permissions.mjs';

const byRoute = (rows) => rows.map(([route, permission]) => `${route} ${permission}`).sort();

// The generated file packs the GET routes under their permission, one line each, so the first load carries them in
// fewer bytes. The web app reads it back as `*` for an id: it must say exactly what the contract says, row by row.
test('the packed route permissions read back as the contract, row by row', () => {
  const packed = /export const routePermissions = `([^`]*)`;/.exec(routePermissionsModule())?.[1] ?? '';
  const read = packed.split('\n').flatMap((line) => {
    const [permission, ...routes] = line.split(' ');
    return routes.map((route) => [`/api/v1/${route}`, permission]);
  });
  const contract = routePermissions().map(([path, permission]) => [path.replace(/\{[^}]+\}/g, '*'), permission]);
  expect(contract.length).toBeGreaterThan(100);
  expect(byRoute(read)).toEqual(byRoute(contract));
});
