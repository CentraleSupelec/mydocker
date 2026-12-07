package fr.centralesupelec.thuv.security;

import fr.centralesupelec.thuv.model.Course;
import fr.centralesupelec.thuv.model.Role;
import fr.centralesupelec.thuv.repository.CourseRepository;
import fr.centralesupelec.thuv.security.dtos.TokenOrigin;
import io.sentry.Sentry;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.security.authentication.DisabledException;
import org.springframework.security.authentication.UsernamePasswordAuthenticationToken;
import org.springframework.security.core.Authentication;
import org.springframework.security.core.GrantedAuthority;
import org.springframework.security.core.context.SecurityContext;
import org.springframework.security.core.context.SecurityContextHolder;
import org.springframework.security.core.userdetails.UserDetails;
import org.springframework.security.core.userdetails.UserDetailsService;
import org.springframework.security.web.context.SecurityContextRepository;
import org.springframework.util.StringUtils;
import org.springframework.web.filter.OncePerRequestFilter;
import jakarta.servlet.FilterChain;
import jakarta.servlet.ServletException;
import jakarta.servlet.http.HttpServletRequest;
import jakarta.servlet.http.HttpServletResponse;

import java.io.IOException;
import java.time.Instant;
import java.util.Collection;
import java.util.Date;
import java.util.List;
import java.util.Optional;
import java.util.Set;
import java.util.UUID;
import java.util.stream.Collectors;

public class JwtAuthenticationFilter extends OncePerRequestFilter {
    /**
     * Response header carrying a fresh token on every authenticated call, so that a page which keeps
     * calling the server keeps its session. Exposed to other origins by SecurityConfig.
     */
    public static final String REFRESHED_TOKEN_HEADER = "X-Refreshed-Token";

    private static final String AUTHORIZATION_HEADER = "Bearer ";
    private static final Set<String> PRIVILEGED_AUTHORITIES = Set.of("ROLE_ADMIN");
    private static final Set<String> PRIVILEGED_ROLES = Set.of("ROLE_ADMIN");

    @Autowired
    private JwtTokenProvider tokenProvider;

    @Autowired
    private UserDetailsService userDetailsService;

    private static final Logger logger = LoggerFactory.getLogger(JwtAuthenticationFilter.class);

    @Autowired
    private SecurityContextRepository securityContextRepository;

    /** Reads the course a magic-link session was opened for, to re-check its external access at renewal. */
    @Autowired
    private CourseRepository courseRepository;

    @Override
    protected void doFilterInternal(
            final HttpServletRequest request,
            final HttpServletResponse response,
            final FilterChain filterChain
    ) throws ServletException, IOException {
        try {
            String jwt = getJwtFromRequest(request);
            // A magic-link token whose course is closed is treated as an invalid one: no
            // authentication and no fresh token, so the entry point answers 401.
            if (StringUtils.hasText(jwt) && tokenProvider.validateToken(jwt) && magicLinkCourseOpen(jwt)) {
                String username = tokenProvider.getUsernameFromJWT(jwt);

                UserDetails userDetails = userDetailsService.loadUserByUsername(username);
                if (!userDetails.isEnabled()) {
                    throw new DisabledException("Account disabled");
                }
                if (isRevoked(jwt, userDetails)) {
                    // Signed out since: no authentication and no fresh token, so the chain goes on
                    // anonymous and the entry point answers 401.
                    logger.info("Refused a token of {} issued before its last sign-out", username);
                } else {
                    String origin = tokenProvider.getOriginFromJWT(jwt);
                    UserDetails principal = effectivePrincipal(userDetails, origin, username);
                    Authentication authentication = new UsernamePasswordAuthenticationToken(
                            principal,
                            null,
                            authoritiesFor(principal, origin, username)
                    );
                    SecurityContext securityContext = SecurityContextHolder.getContext();
                    securityContext.setAuthentication(authentication);
                    securityContextRepository.saveContext(securityContext, request, response);
                    refreshToken(jwt, origin, username, response);
                }
            }
        } catch (DisabledException ex) {
            logger.warn("Disabled user attempted to authenticate");
            SecurityContextHolder.clearContext();
            response.sendError(HttpServletResponse.SC_FORBIDDEN, "Account disabled");
            return;
        } catch (Exception ex) {
            logger.error("Could not authenticate user", ex);
            Sentry.captureException(ex);
        }
        filterChain.doFilter(request, response);
    }

    /**
     * Signing out records the instant on the account (LogoutController); every token of that account
     * issued at or before it is refused, in every tab and on every device. The iat claim carries
     * whole seconds, so a token issued in the second of the sign-out is refused too, and a token
     * without iat is refused once the account has signed out. Never signed out changes nothing.
     */
    private boolean isRevoked(String jwt, UserDetails userDetails) {
        if (!(userDetails instanceof MyUserDetails details) || details.getTokensValidAfter() == null) {
            return false;
        }
        Instant tokensValidAfter = details.getTokensValidAfter();
        Date issuedAt = tokenProvider.getIssuedAtFromJWT(jwt);
        return issuedAt == null || !issuedAt.toInstant().isAfter(tokensValidAfter);
    }

    /**
     * A magic-link session lives only while the course it was opened for stays open to external
     * access, with the condition the magic-link sign-in applies (Course.isExternalAccessClosed). A
     * token naming no course or a malformed one, or a course that no longer exists, fails closed: the
     * guest asks for a new link. Tokens of any other origin never consult the course.
     */
    private boolean magicLinkCourseOpen(String jwt) {
        if (!TokenOrigin.MAGIC_LINK.toString().equals(tokenProvider.getOriginFromJWT(jwt))) {
            return true;
        }
        String username = tokenProvider.getUsernameFromJWT(jwt);
        String courseUuid = tokenProvider.getCourseUuidFromJWT(jwt);
        if (courseUuid == null) {
            logger.warn("Refused magic-link session of {}: the token names no course", username);
            return false;
        }
        UUID uuid;
        try {
            uuid = UUID.fromString(courseUuid);
        } catch (IllegalArgumentException ex) {
            logger.warn("Refused magic-link session of {}: course '{}' is not a UUID", username, courseUuid);
            return false;
        }
        Optional<Course> course = courseRepository.findByUuid(uuid);
        if (course.isEmpty()) {
            logger.warn("Refused magic-link session of {}: course {} not found", username, courseUuid);
            return false;
        }
        if (course.get().isExternalAccessClosed()) {
            logger.info("Refused magic-link session of {}: external access to course {} is closed", username, courseUuid);
            return false;
        }
        return true;
    }

    /**
     * Sliding session: the call is authenticated, so it answers with a token valid for a full
     * lifetime from now, with the subject, email, origin and course (when named) of the presented
     * one. Set before the chain continues, as a controller may commit the response. A token whose
     * origin is missing or unrecognised is not renewed: renewing it would hand it a recognised
     * origin, so it lives out its remaining validity.
     */
    private void refreshToken(String jwt, String origin, String username, HttpServletResponse response) {
        TokenOrigin tokenOrigin = recognisedOrigin(origin);
        if (tokenOrigin == null) {
            return;
        }
        String email = tokenProvider.getEmailFromJWT(jwt);
        String courseUuid = tokenProvider.getCourseUuidFromJWT(jwt);
        response.setHeader(REFRESHED_TOKEN_HEADER, tokenProvider.renewToken(username, email, tokenOrigin, courseUuid));
    }

    private static TokenOrigin recognisedOrigin(String origin) {
        if (origin == null) {
            return null;
        }
        try {
            return TokenOrigin.valueOf(origin);
        } catch (IllegalArgumentException ex) {
            return null;
        }
    }

    /**
     * The principal, not only the Authentication, has to carry the effective roles: permission
     * services such as CoursePermissionService and CourseUpdateService read
     * principal.getAuthorities() rather than the authentication's, so filtering one and not the
     * other would leave administrator decisions reachable from a session that must not have them.
     *
     * <p>A new MyUserDetails is built; the role collection it was given belongs to the user entity and
     * is never mutated.
     */
    private UserDetails effectivePrincipal(UserDetails userDetails, String origin, String username) {
        if (TokenOrigin.grantsPrivilegedAuthority(origin) || !(userDetails instanceof MyUserDetails details)) {
            return userDetails;
        }
        List<Role> retained = details
                .getRoles()
                .stream()
                .filter(role -> !PRIVILEGED_ROLES.contains(role.getName()))
                .collect(Collectors.toList());
        if (retained.size() == details.getRoles().size()) {
            return userDetails;
        }
        logger.warn("Dropped privileged roles for {}: token origin '{}' does not grant them", username, origin);
        return new MyUserDetails(retained, details.getEmail(), details.getUserId(), details.getEnabled());
    }

    /**
     * Roles are re-read from the database on every request, so a token minted before an account was
     * promoted would otherwise carry the new authority. Belt and braces for any principal that is
     * not a MyUserDetails: a new list is built rather than the one the UserDetails hands over.
     */
    private Collection<? extends GrantedAuthority> authoritiesFor(
            UserDetails userDetails, String origin, String username
    ) {
        Collection<? extends GrantedAuthority> authorities = userDetails.getAuthorities();
        if (TokenOrigin.grantsPrivilegedAuthority(origin)) {
            return authorities;
        }
        List<GrantedAuthority> filtered = authorities
                .stream()
                .filter(authority -> !PRIVILEGED_AUTHORITIES.contains(authority.getAuthority()))
                .collect(Collectors.toList());
        if (filtered.size() != authorities.size()) {
            logger.warn("Dropped privileged authorities for {}: token origin '{}' does not grant them", username, origin);
        }
        return filtered;
    }

    private String getJwtFromRequest(HttpServletRequest request) {
        String bearerToken = request.getHeader("Authorization");
        if (StringUtils.hasText(bearerToken) && bearerToken.startsWith(AUTHORIZATION_HEADER)) {
            return bearerToken.substring(AUTHORIZATION_HEADER.length());
        }
        return null;
    }

    @Override
    protected boolean shouldNotFilter(HttpServletRequest request) {
        return request.getServletPath().startsWith("/container/");
    }
}
