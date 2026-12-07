package fr.centralesupelec.thuv.security.controllers;

import fr.centralesupelec.thuv.repository.UserRepository;
import fr.centralesupelec.thuv.security.MyUserDetails;
import org.springframework.http.ResponseEntity;
import org.springframework.security.core.annotation.AuthenticationPrincipal;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

import java.time.Instant;

/**
 * Sign-out on the server: POST /auth/logout records the instant on the signed-in account, so that
 * every token of that account issued until then is refused.
 */
@RestController
@RequestMapping("/auth")
public class LogoutController {
    private final UserRepository userRepository;

    public LogoutController(UserRepository userRepository) {
        this.userRepository = userRepository;
    }

    /**
     * /auth/** is permitAll, so a call whose token the server already refuses arrives without a
     * principal: there is no session to end and nothing is written.
     */
    @PostMapping("/logout")
    public ResponseEntity<Void> logout(@AuthenticationPrincipal MyUserDetails principal) {
        if (principal != null) {
            userRepository.findById(principal.getUserId()).ifPresent(user -> {
                user.setTokensValidAfter(Instant.now());
                userRepository.save(user);
            });
        }
        return ResponseEntity.noContent().build();
    }
}
