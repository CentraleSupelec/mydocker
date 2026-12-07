package fr.centralesupelec.thuv.web.student;

import fr.centralesupelec.thuv.dtos.SaveStateDto;
import fr.centralesupelec.thuv.mappers.LogsMapper;
import fr.centralesupelec.thuv.mappers.SaveStateMapper;
import fr.centralesupelec.thuv.model.UserCourse;
import fr.centralesupelec.thuv.repository.UserCourseRepository;
import fr.centralesupelec.thuv.repository.UserRepository;
import fr.centralesupelec.thuv.security.MyUserDetails;
import fr.centralesupelec.thuv.service.ContainerRequestCreatorService;
import fr.centralesupelec.thuv.service.DelayDeletionService;
import fr.centralesupelec.thuv.service.LogRequestService;
import fr.centralesupelec.thuv.service.RequestContainerService;
import fr.centralesupelec.thuv.service.SaveDataService;
import fr.centralesupelec.thuv.service.SlurmApiService;
import fr.centralesupelec.thuv.service.ShutdownContainerService;
import fr.centralesupelec.thuv.storage.ContainerStorage;
import fr.centralesupelec.thuv.storage.ShutdownStatusStorage;
import org.junit.jupiter.api.Test;
import org.springframework.http.HttpStatus;
import org.springframework.http.ResponseEntity;

import java.time.ZoneId;
import java.util.Date;
import java.util.Optional;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

/** GET docker/{courseId}/save-state, student side. No Spring context, no database. */
class ContainerControllerSaveStateTest {

    private static final long USER_ID = 7L;
    private static final long COURSE_ID = 42L;

    private final UserCourseRepository userCourseRepository = mock(UserCourseRepository.class);
    private final MyUserDetails principal = mock(MyUserDetails.class);

    private ContainerController controller() {
        when(principal.getUserId()).thenReturn(USER_ID);
        return new ContainerController(
                mock(ContainerStorage.class),
                mock(RequestContainerService.class),
                mock(SaveDataService.class),
                userCourseRepository,
                mock(UserRepository.class),
                mock(ContainerRequestCreatorService.class),
                new SaveStateMapper(),
                mock(LogRequestService.class),
                mock(ShutdownContainerService.class),
                mock(ShutdownStatusStorage.class),
                mock(DelayDeletionService.class),
                ZoneId.of("UTC"),
                new LogsMapper(),
                mock(SlurmApiService.class)
        );
    }

    @Test
    void neverSavedAnswers200WithANullDate() {
        UserCourse userCourse = new UserCourse();
        userCourse.setSavedAt(null);
        when(userCourseRepository.findByUserIdAndCourseId(USER_ID, COURSE_ID))
                .thenReturn(Optional.of(userCourse));

        ResponseEntity<?> response = controller().getSaveState(COURSE_ID, principal);

        assertEquals(HttpStatus.OK, response.getStatusCode());
        SaveStateDto body = assertInstanceOf(SaveStateDto.class, response.getBody());
        assertNull(body.getSavedAt());
    }

    @Test
    void savedAnswers200WithTheDate() {
        UserCourse userCourse = new UserCourse();
        userCourse.setSavedAt(new Date(1772884800000L));
        when(userCourseRepository.findByUserIdAndCourseId(USER_ID, COURSE_ID))
                .thenReturn(Optional.of(userCourse));

        ResponseEntity<?> response = controller().getSaveState(COURSE_ID, principal);

        assertEquals(HttpStatus.OK, response.getStatusCode());
        SaveStateDto body = assertInstanceOf(SaveStateDto.class, response.getBody());
        assertEquals(1772884800000L, body.getSavedAt());
    }

    @Test
    void notEnrolledAnswers404() {
        when(userCourseRepository.findByUserIdAndCourseId(USER_ID, COURSE_ID))
                .thenReturn(Optional.empty());

        ResponseEntity<?> response = controller().getSaveState(COURSE_ID, principal);

        assertEquals(HttpStatus.NOT_FOUND, response.getStatusCode());
    }
}
