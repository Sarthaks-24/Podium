import { describe, expect, it } from 'vitest';
import { NOT_FOUND, ROUTES, forbiddenText, mainNav, matchRoute, mayOpen, routeTitle } from './routing';

describe('route table', () => {
  it('gives every route a title', () => {
    for (const r of [...ROUTES, NOT_FOUND]) expect(r.title.trim(), r.name).not.toBe('');
  });

  it('reads titles from the table', () => {
    expect(routeTitle('dashboard')).toBe('Dashboard');
    expect(routeTitle('contest-console')).toBe('Live');
    expect(routeTitle('not-found')).toBe('Page not found');
  });

  it('puts every organiser screen in a section, and every signed-in screen too', () => {
    for (const r of ROUTES) {
      if (r.role) expect(r.section, r.name).toBeDefined();
      if (r.section === 'student') expect(r.role, r.name).toBeUndefined();
    }
  });
});

describe('who may open a screen', () => {
  const dashboard = matchRoute('/admin/dashboard').route;
  const bank = matchRoute('/admin/problems').route;
  const contest = matchRoute('/contests/week-6').route;

  it('lets admins and owners into the Dashboard, at its old address too', () => {
    expect(mayOpen(dashboard, 'owner')).toBe(true);
    expect(mayOpen(dashboard, 'admin')).toBe(true);
    expect(mayOpen(dashboard, 'organiser')).toBe(false);
    expect(mayOpen(dashboard, 'student')).toBe(false);
    expect(matchRoute('/admin/people').route.name).toBe('dashboard');
  });

  it('lets every organising role into the organiser screens', () => {
    expect(mayOpen(bank, 'organiser')).toBe(true);
    expect(mayOpen(bank, 'admin')).toBe(true);
    expect(mayOpen(bank, 'owner')).toBe(true);
    expect(mayOpen(bank, 'student')).toBe(false);
    expect(mayOpen(bank, undefined)).toBe(false);
  });

  it('lets anyone into a row without a role', () => {
    expect(mayOpen(contest, 'student')).toBe(true);
    expect(mayOpen(NOT_FOUND, undefined)).toBe(true);
  });

  it('says who may open a closed screen, by its section', () => {
    expect(forbiddenText(dashboard)).toBe('Only admins and owners can open the Dashboard.');
    expect(forbiddenText(bank)).toBe('Only organisers can manage problems.');
    expect(forbiddenText(matchRoute('/admin/contests/4/console').route)).toBe('Only organisers can manage contests.');
  });
});

describe('main navigation', () => {
  it('names the links by role, the Dashboard for admins and owners', () => {
    expect(mainNav('student').map((l) => l.label)).toEqual(['Contests']);
    expect(mainNav('organiser').map((l) => l.label)).toEqual(['Contests', 'Problems']);
    expect(mainNav('admin').map((l) => l.label)).toEqual(['Contests', 'Problems', 'Dashboard']);
    expect(mainNav('owner').map((l) => l.label)).toEqual(['Contests', 'Problems', 'Dashboard']);
  });

  it('adds Battles for a student only when the server has them on', () => {
    expect(mainNav('student', true).map((l) => l.label)).toEqual(['Contests', 'Battles']);
    expect(mainNav('student', false).map((l) => l.label)).toEqual(['Contests']);
    expect(mainNav('organiser', true).map((l) => l.label)).toEqual(['Contests', 'Problems', 'Battles']);
    expect(mainNav('owner', true).map((l) => l.label)).toEqual(['Contests', 'Problems', 'Battles', 'Dashboard']);
    for (const l of mainNav('student', true)) expect(matchRoute(l.href).route.section, l.href).toBe(l.section);
    expect(matchRoute('/battles/join/K7Q2').params).toEqual({ code: 'K7Q2' });
  });

  it('adds Points for a student only when contest points are on', () => {
    expect(mainNav('student', false, true).map((l) => l.label)).toEqual(['Contests', 'Points']);
    expect(mainNav('student', true, true).map((l) => l.label)).toEqual(['Contests', 'Battles', 'Points']);
    expect(mainNav('student', false, false).map((l) => l.label)).toEqual(['Contests']);
    expect(mainNav('admin', true, true).map((l) => l.label)).toEqual(['Contests', 'Problems', 'Battles', 'Dashboard']);
    expect(matchRoute('/points').route.section).toBe('points');
  });

  it('links each section to a screen of that section', () => {
    for (const l of mainNav('owner')) expect(matchRoute(l.href).route.section, l.href).toBe(l.section);
    for (const l of mainNav('student')) expect(matchRoute(l.href).route.section, l.href).toBe(l.section);
  });
});
