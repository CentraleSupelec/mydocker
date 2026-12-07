package fr.centralesupelec.thuv.model;

import fr.centralesupelec.thuv.activity_logging.model.ActivityLogRecord;
import lombok.Data;
import lombok.EqualsAndHashCode;
import jakarta.persistence.*;
import jakarta.validation.constraints.NotBlank;
import lombok.ToString;

import java.time.Instant;
import java.util.*;

@Entity
@Table(name = "users", indexes = {
        @Index(columnList = "username", unique = true),
        // Named to match changeset 46, so that liquibase:diff sees the constraint the changeset
        // created rather than proposing to drop it as an unknown extra.
        @Index(name = "uk_users_email", columnList = "email", unique = true)
})
@Data
@EqualsAndHashCode(of = {"id"})
public class User {
    @Id
    @GeneratedValue(strategy = GenerationType.IDENTITY)
    private Long id;

    @NotBlank
    @Column(columnDefinition = "CITEXT")
    private String email;

    @NotBlank
    @Column(columnDefinition = "CITEXT")
    private String username;

    @NotBlank
    private String name;

    @NotBlank
    private String lastname;

    private Boolean enabled = true;

    /**
     * Tokens of this account issued at or before this instant are refused. Null when the account
     * never signed out.
     */
    @Column(name = "tokens_valid_after")
    private Instant tokensValidAfter;

    public Set<UserCourse> getUserCourses() {
        return userCourses;
    }

    /*
     * Relationships
     */
    @ToString.Exclude
    @OneToMany(
        cascade = { CascadeType.PERSIST, CascadeType.REMOVE, CascadeType.MERGE },
        fetch = FetchType.LAZY,
        mappedBy = "user",
        orphanRemoval = true
    )
    private Set<UserCourse> userCourses = new HashSet<>();

    @ManyToMany(fetch = FetchType.EAGER, cascade = CascadeType.DETACH)
    @JoinTable(
            name = "users_roles",
            joinColumns = @JoinColumn(
                    name = "user_id", referencedColumnName = "id"
            ),
            inverseJoinColumns = @JoinColumn(
                    name = "role_id", referencedColumnName = "id"
            )
    )
    private Collection<Role> roles = new ArrayList<>();

    @ToString.Exclude
    @OneToMany(
        fetch = FetchType.LAZY,
        mappedBy = "creator",
        cascade = { CascadeType.REMOVE }
    )
    private Set<Course> createdCourses = new HashSet<>();

    public boolean addCourse(Course course) {
        Optional<UserCourse> userCourseOptional = this.userCourses
                .stream()
                .filter(userCourse -> userCourse.getCourse().equals(course))
                .findFirst();
        if (userCourseOptional.isPresent()) {
            return false;
        }
        UserCourse userCourse = new UserCourse();
        userCourse.setCourse(course);
        this.addUserCourse(userCourse);
        return true;
    }

    public void removeCourse(Course course) {
        Optional<UserCourse> userCourseOptional = this.userCourses
                .stream()
                .filter(userCourse -> userCourse.getCourse().getId().equals(course.getId()))
                .findAny();
        // removeUserCourse removes from the set before clearing the user: UserCourse hashes on its user
        userCourseOptional.ifPresent(this::removeUserCourse);
    }

    public void addUserCourse(UserCourse userCourse) {
        // Set the user before adding: UserCourse hashes on its user, so it must not change once in the set
        userCourse.setUser(this);
        this.userCourses.add(userCourse);
    }

    public void removeUserCourse(UserCourse userCourse) {
        this.userCourses.remove(userCourse);
        userCourse.setUser(null);
    }

    @ToString.Exclude
    @OneToMany(mappedBy = "user", fetch = FetchType.LAZY)
    private List<ActivityLogRecord> logs = new ArrayList<>();

    @PreRemove
    public void removeUserFromLogs() {
        for (ActivityLogRecord log: logs) {
            log.setUser(null);
        }
    }
}
