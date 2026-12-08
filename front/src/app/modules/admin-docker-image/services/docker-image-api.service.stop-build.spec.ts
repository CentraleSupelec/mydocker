import { TestBed } from '@angular/core/testing';
import { HttpClientTestingModule, HttpTestingController } from '@angular/common/http/testing';

import { APP_CONFIG } from '../../../app-config';
import { DockerImageApiService } from './docker-image-api.service';

/**
 * Stopping a build: POST {back_url}images/{imageId}/build/{buildId}/stop. No body is needed; the
 * back answers 200 with no body, 404 for an unknown build, 409 for a build not in progress.
 */
describe('DockerImageApiService stopDockerImageBuild', () => {
  let service: DockerImageApiService;
  let httpMock: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [HttpClientTestingModule],
      providers: [{ provide: APP_CONFIG, useValue: { back_url: 'http://back/' } }],
    });
    service = TestBed.inject(DockerImageApiService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => httpMock.verify());

  it('posts to images/{imageId}/build/{buildId}/stop', () => {
    let done = false;
    service.stopDockerImageBuild(7, 42).subscribe(() => (done = true));

    const request = httpMock.expectOne('http://back/images/7/build/42/stop');
    expect(request.request.method).toBe('POST');
    request.flush(null);
    expect(done).toBeTrue();
  });
});
