import { TestBed } from '@angular/core/testing';

import { DeploymentApiService } from './deployment-api.service';
import { HttpClientTestingModule, HttpTestingController } from "@angular/common/http/testing";
import { APP_CONFIG } from "../../../app-config";

describe('DeploymentApiService', () => {
  let service: DeploymentApiService;
  let httpMock: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [
        HttpClientTestingModule,
      ],
      providers: [
        {
          provide: APP_CONFIG,
          useValue: { back_url: 'http://back/' }
        }
      ]
    });
    service = TestBed.inject(DeploymentApiService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
  });

  it('should be created', () => {
    expect(service).toBeTruthy();
  });

  it('asks for one page with the page and size parameters', () => {
    const body = { content: [], totalElements: 60 };
    let received: unknown;

    service.getDeployments(0, 25).subscribe(response => received = response);

    const req = httpMock.expectOne(r => r.url === 'http://back/admin/deployment');
    expect(req.request.method).toBe('GET');
    expect(req.request.params.get('page')).toBe('0');
    expect(req.request.params.get('size')).toBe('25');
    req.flush(body);
    expect(received).toEqual(body);
  });

  it('asks for a later page by its number', () => {
    service.getDeployments(2, 25).subscribe();

    const req = httpMock.expectOne(r => r.url === 'http://back/admin/deployment');
    expect(req.request.params.get('page')).toBe('2');
    expect(req.request.params.get('size')).toBe('25');
    req.flush({ content: [], totalElements: 60 });
  });
});
