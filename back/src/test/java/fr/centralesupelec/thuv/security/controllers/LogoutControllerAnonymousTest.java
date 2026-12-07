package fr.centralesupelec.thuv.security.controllers;

import fr.centralesupelec.thuv.repository.UserRepository;
import org.junit.jupiter.api.Test;
import org.springframework.http.ResponseEntity;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.verifyNoInteractions;

/**
 * POST /auth/logout is open to anonymous calls (/auth/** is permitAll): a sign-out with a token the
 * server already refuses reaches the controller without a principal. It must not fail, and has
 * nothing to record.
 */
class LogoutControllerAnonymousTest {
    @Test
    void signingOutWithoutASessionAnswers204AndWritesNothing() {
        UserRepository userRepository = mock(UserRepository.class);

        ResponseEntity<Void> answer = new LogoutController(userRepository).logout(null);

        assertEquals(204, answer.getStatusCode().value());
        verifyNoInteractions(userRepository);
    }
}
