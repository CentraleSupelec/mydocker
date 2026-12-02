import { appConstantFactory, DEFAULT_POLLING_INTERVAL_IN_MILLISECONDS } from './app-config';

describe('appConstantFactory polling interval', () => {
  let saved: unknown;

  beforeEach(() => {
    // @ts-ignore
    saved = window['MY_DOCKER_APP_CONSTANTS'];
  });

  afterEach(() => {
    // @ts-ignore
    window['MY_DOCKER_APP_CONSTANTS'] = saved;
  });

  function intervalFor(constants: unknown): number | undefined {
    // @ts-ignore
    window['MY_DOCKER_APP_CONSTANTS'] = constants;
    return appConstantFactory().polling_interval_in_milliseconds;
  }

  it('keeps a configured positive interval', () => {
    expect(intervalFor({ polling_interval_in_milliseconds: 60000 })).toBe(60000);
    expect(intervalFor({ polling_interval_in_milliseconds: '60000' })).toBe(60000);
  });

  // A config.js without the key made the course list poll with no pause.
  it('falls back to 30 s when the setting is missing or invalid', () => {
    expect(DEFAULT_POLLING_INTERVAL_IN_MILLISECONDS).toBe(30000);
    expect(intervalFor({})).toBe(30000);
    expect(intervalFor(undefined)).toBe(30000);
    expect(intervalFor({ polling_interval_in_milliseconds: 0 })).toBe(30000);
    expect(intervalFor({ polling_interval_in_milliseconds: -5 })).toBe(30000);
    expect(intervalFor({ polling_interval_in_milliseconds: '' })).toBe(30000);
    expect(intervalFor({ polling_interval_in_milliseconds: 'abc' })).toBe(30000);
    expect(intervalFor({ polling_interval_in_milliseconds: null })).toBe(30000);
    expect(intervalFor({ polling_interval_in_milliseconds: NaN })).toBe(30000);
  });
});
